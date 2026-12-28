package main

import "testing"

func TestHistory(t *testing.T) {
	l := []sample{{T: 60, CPU: 10, Apps: map[string]use{"a": {CPU: 4}}}, {T: 90, CPU: 30}, {T: 600, CPU: 50}}
	b := bucket(l, 0, 300)
	if len(b) != 2 || b[0].CPU != 20 || b[0].Apps["a"].CPU != 2 || b[1].CPU != 50 {
		t.Error(b)
	}
	if len(bucket(nil, 0, 300)) != 0 || field("usage_usec 42\nx 1\n", "usage_usec") != 42 {
		t.Error("ayrıştırma")
	}
}

func TestNetBytes(t *testing.T) {
	text := "Inter-|x\n    lo: 5 0 0 0 0 0 0 0 5 0\n  eth0: 100 1 0 0 0 0 0 0 200 1\n veth0: 7 0 0 0 0 0 0 0 7 0\n"
	if rx, tx := netBytes(text, hostNIC); rx != 100 || tx != 200 {
		t.Error(rx, tx)
	}
	if rate(10, 20, 1) != 0 || rate(30, 10, 2) != 10 {
		t.Error("hız")
	}
}
