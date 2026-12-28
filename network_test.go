package main

import "testing"

func TestNet(t *testing.T) {
	c := NetConfig{Open: true, Allow: []string{"192.168.1.0/24"}}
	if !netAllowed(c, "127.0.0.1", "/") || !netAllowed(c, "192.168.1.7", "/") || !netAllowed(c, "::ffff:192.168.1.7", "/") {
		t.Error("izinli reddedildi")
	}
	if netAllowed(c, "192.168.2.7", "/") || netAllowed(c, "192.168.1.7", "/sistem-terminali") || netAllowed(NetConfig{}, "192.168.1.7", "/") {
		t.Error("izinsiz kabul edildi")
	}
	if _, err := prefixes([]string{"0.0.0.0/0"}); err == nil {
		t.Error("her yere açık aralık")
	}
}
