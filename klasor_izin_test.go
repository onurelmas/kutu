package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestProcessUsers(t *testing.T) {
	in := "Uid:\t0\t0\t0\t0\nGid:\t0\t0\t0\t0\nUid:\t101\t101\t101\t101\nGid:\t101\t101\t101\t101\nUid:\t101\t101\t101\t101\nGid:\t101\t101\t101\t101\n"
	if got := processUsers(in); !slices.Equal(got, []string{"101:101"}) {
		t.Fatal(got)
	}
}

func TestHasSSH(t *testing.T) {
	d := t.TempDir()
	if hasSSH(d) {
		t.Fatal("boş klasör")
	}
	os.MkdirAll(filepath.Join(d, "ali", ".ssh"), 0700)
	if !hasSSH(d) || !hasSSH(filepath.Join(d, "ali")) {
		t.Fatal(".ssh bulunamadı")
	}
}
