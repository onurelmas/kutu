package main

import "testing"

func TestPublicName(t *testing.T) {
	for n, want := range map[string]bool{"ornek.com": true, "a.ornek.com.tr": true, "web.ev.lan": false, "kutu": false, "x.local": false} {
		if publicName(n) != want {
			t.Error(n)
		}
	}
}
