package omiaudio

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"time"
)

// SampleRate is the rate every model call and the VAD work at.
const SampleRate = 16000

// decodeAudio turns an uploaded file into 16 kHz mono float samples. WAV
// (integer PCM or float) is read here; anything else goes through ffmpeg.
func decodeAudio(ctx context.Context, data []byte) ([]float32, error) {
	if samples, rate, err := parseWAV(data); err == nil {
		return resampleLinear(samples, rate, SampleRate), nil
	}
	return ffmpegDecode(ctx, data)
}

// parseWAV reads a RIFF/WAVE file; for more than one channel it keeps the first.
func parseWAV(data []byte) ([]float32, int, error) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, 0, errors.New("not a WAV file")
	}
	var (
		format, channels, bits uint16
		rate                   uint32
		pcm                    []byte
		haveFmt                bool
	)
	for p := 12; p+8 <= len(data); {
		id := string(data[p : p+4])
		size := int(binary.LittleEndian.Uint32(data[p+4 : p+8]))
		body := data[p+8:]
		if size > len(body) || size < 0 {
			size = len(body) // a streamed WAV can carry a bogus data size
		}
		body = body[:size]
		switch id {
		case "fmt ":
			if len(body) < 16 {
				return nil, 0, errors.New("short fmt chunk")
			}
			format = binary.LittleEndian.Uint16(body[0:2])
			channels = binary.LittleEndian.Uint16(body[2:4])
			rate = binary.LittleEndian.Uint32(body[4:8])
			bits = binary.LittleEndian.Uint16(body[14:16])
			if format == 0xFFFE && len(body) >= 26 { // WAVE_FORMAT_EXTENSIBLE: the subformat's first 2 bytes
				format = binary.LittleEndian.Uint16(body[24:26])
			}
			haveFmt = true
		case "data":
			pcm = body
		}
		p += 8 + size + size%2
	}
	if !haveFmt || pcm == nil {
		return nil, 0, errors.New("WAV without fmt or data chunk")
	}
	if channels == 0 || rate == 0 {
		return nil, 0, errors.New("WAV with zero channels or rate")
	}
	width := int(bits) / 8
	frame := width * int(channels)
	if frame == 0 {
		return nil, 0, errors.New("WAV with zero sample width")
	}
	n := len(pcm) / frame
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		s := pcm[i*frame : i*frame+width]
		switch {
		case format == 1 && bits == 16:
			out[i] = float32(int16(binary.LittleEndian.Uint16(s))) / 32768
		case format == 1 && bits == 8:
			out[i] = (float32(s[0]) - 128) / 128
		case format == 1 && bits == 24:
			v := int32(uint32(s[0])<<8|uint32(s[1])<<16|uint32(s[2])<<24) >> 8
			out[i] = float32(v) / 8388608
		case format == 1 && bits == 32:
			out[i] = float32(int32(binary.LittleEndian.Uint32(s))) / 2147483648
		case format == 3 && bits == 32:
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(s))
		case format == 3 && bits == 64:
			out[i] = float32(math.Float64frombits(binary.LittleEndian.Uint64(s)))
		default:
			return nil, 0, fmt.Errorf("unsupported WAV encoding (format %d, %d bits)", format, bits)
		}
	}
	return out, int(rate), nil
}

// ffmpegInputFormats are the containers ffmpeg may read an upload as (the same list as the builder's
// audio_convert.py). Without it an uploaded HLS playlist or concat list makes ffmpeg read other files on this
// server, or URLs, into the transcript.
const ffmpegInputFormats = "wav,w64,mp3,ogg,flac,mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,aac,aiff,caf,amr"

// ffmpegArgs is the command line that turns the file src into 16 kHz mono s16le on stdout, reading only plain
// audio containers and only that file.
func ffmpegArgs(src string) []string {
	return []string{"-hide_banner", "-loglevel", "error", "-format_whitelist", ffmpegInputFormats,
		"-protocol_whitelist", "file", "-i", src, "-ac", "1", "-ar", "16000", "-f", "s16le", "pipe:1"}
}

// ffmpegDecode converts any audio format ffmpeg reads to 16 kHz mono float samples. The input goes through a
// file, not a pipe: the protocol whitelist then names one file, and m4a/mp4 keep their index at the end.
func ffmpegDecode(ctx context.Context, data []byte) ([]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	f, err := os.CreateTemp("", "argos-omi-audio-")
	if err != nil {
		return nil, fmt.Errorf("could not store the audio for ffmpeg: %v", err)
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("could not store the audio for ffmpeg: %v", err)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", ffmpegArgs(f.Name())...)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("audio is not WAV and ffmpeg is not installed (build Argos with ARGOS_FFMPEG=1)")
		}
		return nil, fmt.Errorf("ffmpeg could not read the audio: %v: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	return pcm16ToFloat(out.Bytes()), nil
}

// pcm16ToFloat reads little-endian signed 16-bit samples; an odd last byte is dropped.
func pcm16ToFloat(pcm []byte) []float32 {
	n := len(pcm) / 2
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		out[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
	}
	return out
}

// resampleLinear picks the nearest earlier sample for each output position:
// the resampler omi-audio used, kept so audio reaches the models unchanged.
func resampleLinear(x []float32, from, to int) []float32 {
	if from == to || len(x) == 0 || from <= 0 {
		return x
	}
	nOut := int(math.Round(float64(len(x)) * float64(to) / float64(from)))
	if nOut < 1 {
		nOut = 1
	}
	out := make([]float32, nOut)
	ratio := float64(from) / float64(to)
	for i := range out {
		idx := int(float64(i) * ratio)
		if idx >= len(x) {
			idx = len(x) - 1
		}
		out[i] = x[idx]
	}
	return out
}

// wavBytes encodes 16 kHz mono float samples as a 16-bit PCM WAV file.
func wavBytes(samples []float32) []byte {
	var b bytes.Buffer
	dataLen := len(samples) * 2
	b.Grow(44 + dataLen)
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+dataLen))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, uint32(SampleRate))
	_ = binary.Write(&b, binary.LittleEndian, uint32(SampleRate*2))
	_ = binary.Write(&b, binary.LittleEndian, uint16(2))
	_ = binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(dataLen))
	buf := make([]byte, 2)
	for _, s := range samples {
		v := float64(s) * 32767
		if v > 32767 {
			v = 32767
		} else if v < -32768 {
			v = -32768
		}
		binary.LittleEndian.PutUint16(buf, uint16(int16(v)))
		b.Write(buf)
	}
	return b.Bytes()
}
