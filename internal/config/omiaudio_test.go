package config

import "testing"

func TestOmiAudio_Defaults(t *testing.T) {
	c := OmiAudioConfig{URL: "http://argos:8080/"}.OmiAudioDefaults()
	if c.URL != "http://argos:8080" || c.STTModel != "whisper-1" || c.TTSModel != "tts-1" || c.App != "omi" ||
		c.Language != "en" || c.SpeakerMatch != 0.75 || c.MinSilenceMs != 1000 || c.MaxUtteranceSeconds != 12 {
		t.Fatalf("defaults: %+v", c)
	}
}

func TestOmiAudio_Validate(t *testing.T) {
	for _, bad := range []OmiAudioConfig{{SpeakerMatch: 1.5}, {MinSilenceMs: -1}, {URL: "argos:8080"}} {
		bad := bad
		if err := validateOmiAudioConfig(&Config{OmiAudio: &bad}); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if err := validateOmiAudioConfig(&Config{}); err != nil {
		t.Fatal(err)
	}
}
