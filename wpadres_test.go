package main

import "testing"

func TestMovedWPAddress(t *testing.T) {
	for _, c := range []struct {
		current, oldDomain string
		oldPort            int
		domain             string
		port               int
		want               string
	}{
		{"http://localhost:8200", "", 8200, "ornek.com", 8200, "https://ornek.com"},
		{"http://localhost:8200", "ornek.com", 8200, "ornek.com", 8200, "https://ornek.com"}, // önceden güncellenmemiş kayıt
		{"https://ornek.com", "ornek.com", 8200, "yeni.com", 8200, "https://yeni.com"},
		{"http://localhost:8200", "", 8200, "", 8201, "http://localhost:8201"},
		{"https://ornek.com", "ornek.com", 8200, "ornek.com", 8200, ""},
		{"https://elle.example", "", 8200, "ornek.com", 8200, ""},
	} {
		if got := movedWPAddress(c.current, c.oldDomain, c.oldPort, c.domain, c.port); got != c.want {
			t.Errorf("%+v: gelen %q", c, got)
		}
	}
}
