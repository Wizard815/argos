package server

import "testing"

func TestBlockedWhy(t *testing.T) {
	s := &Server{blocked: map[string]bool{"big-cpu": true}}
	for model, want := range map[string]bool{"big-cpu": true, "big-cpu--mm1": true, "big-cpu--64k": false, "other": false} {
		if got := s.blockedWhy(model) != ""; got != want {
			t.Errorf("blockedWhy(%q) blocked=%v, want %v", model, got, want)
		}
	}
}
