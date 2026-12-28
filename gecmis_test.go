package main

import (
	"path/filepath"
	"testing"
)

func TestNotices(t *testing.T) {
	file := filepath.Join(t.TempDir(), "n")
	for _, s := range []string{"ilk", "son"} {
		if err := appendNotice(file, notice{Subject: s}); err != nil {
			t.Fatal(err)
		}
	}
	if l := readNotices(file); len(l) != 2 || l[0].Subject != "son" {
		t.Fatal(l)
	}
}
