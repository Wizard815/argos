package omiaudio

import (
	"fmt"
	"math"
)

// The energy VAD omi-audio used, ported as is: an AGC'd signal-relative
// threshold with hysteresis, on a fixed 30 ms window grid over the stream.
const (
	vadWinMs        = 30
	vadStep         = SampleRate * vadWinMs / 1000
	vadThreshRel    = 0.12
	vadMinSpeechMs  = 300
	vadCutSearchMs  = 1500
	minSpeechSample = SampleRate * vadMinSpeechMs / 1000
)

type span struct{ a, b int } // absolute sample indexes [a, b)

type rmsAt struct {
	t   int
	rms float64
}

// energyVAD endpoints a running stream and returns finished utterance spans.
type energyVAD struct {
	n         int     // samples analysed so far == absolute index of the next window
	peak      float64 // rolling level the threshold follows (AGC)
	inSpeech  bool
	start     int
	lastVoice int
	rest      []float32 // less than one window carried to the next feed
	minSil    int
	maxUt     int
	recent    []rmsAt // ring of the most recent windows, to place a max-length cut
	recentCap int
}

func newEnergyVAD(minSilenceMs int, maxUtteranceSeconds float64) *energyVAD {
	return &energyVAD{
		peak:      0.02,
		lastVoice: -1,
		minSil:    minSilenceMs * SampleRate / 1000,
		maxUt:     int(maxUtteranceSeconds * SampleRate),
		recentCap: max(1, vadCutSearchMs/vadWinMs),
	}
}

func (v *energyVAD) thr() float64 { return math.Max(0.004, v.peak*vadThreshRel) }

func (v *energyVAD) updatePeak(rms float64) {
	if rms > v.peak {
		v.peak = rms
	} else {
		v.peak = math.Max(0.02, v.peak*0.9995)
	}
}

// retainFrom is the oldest absolute sample a span still to come can start at.
func (v *energyVAD) retainFrom() int {
	if v.inSpeech {
		return v.start
	}
	return v.n
}

// feed appends 16 kHz audio and returns the spans it completed.
func (v *energyVAD) feed(chunk []float32) []span {
	var out []span
	if len(v.rest) > 0 {
		chunk = append(append([]float32(nil), v.rest...), chunk...)
	}
	nwin := len(chunk) / vadStep
	base := v.n
	for k := 0; k < nwin; k++ {
		var sum float64
		for _, s := range chunk[k*vadStep : (k+1)*vadStep] {
			sum += float64(s) * float64(s)
		}
		rms := math.Sqrt(sum/vadStep + 1e-12)
		v.updatePeak(rms)
		t := base + k*vadStep
		thr := v.thr()
		exitThr := thr * 0.5
		v.pushRecent(rmsAt{t, rms})
		if !v.inSpeech {
			if rms >= thr {
				v.inSpeech = true
				v.start = t
				v.lastVoice = t
			}
			continue
		}
		if rms >= exitThr {
			v.lastVoice = t + vadStep
		}
		if t-v.lastVoice >= v.minSil {
			if v.lastVoice-v.start >= minSpeechSample {
				out = append(out, span{v.start, v.lastVoice})
			}
			v.inSpeech = false
		} else if v.maxUt > 0 && t-v.start >= v.maxUt {
			// still talking: cut at the quietest recent window, so no word is split
			cut := v.quietCut(t)
			out = append(out, span{v.start, cut})
			v.start = cut
		}
	}
	v.n = base + nwin*vadStep
	v.rest = append(v.rest[:0], chunk[nwin*vadStep:]...)
	return out
}

func (v *energyVAD) pushRecent(r rmsAt) {
	if len(v.recent) == v.recentCap {
		copy(v.recent, v.recent[1:])
		v.recent = v.recent[:len(v.recent)-1]
	}
	v.recent = append(v.recent, r)
}

// quietCut is the start of the quietest recent window that leaves a real utterance behind.
func (v *energyVAD) quietCut(now int) int {
	floor := v.start + minSpeechSample
	best, bestRMS := -1, math.Inf(1)
	for _, r := range v.recent {
		if r.t < floor || r.t > now {
			continue
		}
		if r.rms < bestRMS || (r.rms == bestRMS && r.t < best) {
			best, bestRMS = r.t, r.rms
		}
	}
	if best < 0 {
		return now
	}
	return best
}

// flush ends an utterance still in progress (the stream or file is over).
func (v *energyVAD) flush() (span, bool) {
	if v.inSpeech && v.lastVoice-v.start >= minSpeechSample {
		v.inSpeech = false
		return span{v.start, v.lastVoice}, true
	}
	return span{}, false
}

// sessionAudio holds a live stream's 16 kHz audio by absolute sample index,
// only as far back as an utterance in progress can reach.
type sessionAudio struct {
	buf   []float32
	start int // absolute index of buf[0]
}

func (s *sessionAudio) append(x []float32) { s.buf = append(s.buf, x...) }

func (s *sessionAudio) end() int { return s.start + len(s.buf) }

// discardBefore lets go of audio before absolute index idx.
func (s *sessionAudio) discardBefore(idx int) {
	cut := min(max(idx-s.start, 0), len(s.buf))
	if cut == 0 {
		return
	}
	s.start += cut
	rest := s.buf[cut:]
	if cap(rest) > 4*len(rest)+SampleRate*32 { // give back the old backing array now and then
		s.buf = append(make([]float32, 0, len(rest)+SampleRate*32), rest...)
	} else {
		s.buf = rest
	}
}

// slice copies absolute samples [a, b), clipped to what is held.
func (s *sessionAudio) slice(a, b int) []float32 {
	a = max(a, s.start)
	b = min(b, s.end())
	if b <= a {
		return nil
	}
	return append([]float32(nil), s.buf[a-s.start:b-s.start]...)
}

// speakerTracker clusters voices greedily: a new embedding joins the closest
// centroid at or above match, or starts a new speaker.
type speakerTracker struct {
	centroids [][]float64
	last      int
	match     float64
}

func normalize(v []float64) []float64 {
	var n float64
	for _, x := range v {
		n += x * x
	}
	n = math.Sqrt(n) + 1e-9
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = x / n
	}
	return out
}

func (t *speakerTracker) assign(emb []float64) int {
	if emb == nil {
		return t.last
	}
	e := normalize(emb)
	if len(t.centroids) == 0 {
		t.centroids = append(t.centroids, e)
		t.last = 0
		return 0
	}
	best, bestSim := -1, -2.0
	for i, c := range t.centroids {
		if len(c) != len(e) {
			continue
		}
		var sim float64
		for j := range c {
			sim += c[j] * e[j]
		}
		if sim > bestSim {
			best, bestSim = i, sim
		}
	}
	if best >= 0 && bestSim >= t.match {
		n := float64(len(t.centroids))
		c := t.centroids[best]
		for j := range c {
			c[j] = (c[j]*n + e[j]) / (n + 1)
		}
		t.centroids[best] = normalize(c)
		t.last = best
		return best
	}
	t.centroids = append(t.centroids, e)
	t.last = len(t.centroids) - 1
	return t.last
}

func speakerLabel(i int) string { return fmt.Sprintf("SPEAKER_%02d", i) }
