package main

import "testing"

func TestWolProxy_ParseBroadcast(t *testing.T) {
	for in, ok := range map[string]bool{"255.255.255.255": true, "192.168.1.255": true, "": false, "ff02::1": false, "lan": false} {
		if got, err := parseBroadcast(in); (err == nil) != ok || (ok && got.String() != in) {
			t.Fatalf("parseBroadcast(%q) = %v, %v", in, got, err)
		}
	}
}
