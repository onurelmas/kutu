package main

import (
	"strings"
	"testing"
)

func TestDataPath(t *testing.T) {
	for _, p := range []string{"/data", "/var/lib/mysql/"} {
		if !dataPath(p) {
			t.Error("reddedildi:", p)
		}
	}
	for _, p := range []string{"", "data", "/", "//", "/..", "/:/host", "/srv:/x", "/a\nb"} {
		if dataPath(p) {
			t.Error("kabul edildi:", p)
		}
	}
}

func TestPermissions(t *testing.T) {
	a := App{Name: "a", Services: []Service{{Name: "web", Image: "x\nsahte", Restrict: "gevsek", Links: []string{"db"}}}}
	l := permissions(a)
	if len(l) != 3 {
		t.Fatal(l)
	}
	for _, p := range l {
		if strings.Contains(p, "\n") {
			t.Error("satır eklenebiliyor")
		}
	}
}

func TestBind(t *testing.T) {
	s := Service{Name: "web", Port: 80, HostPort: 8100}
	args := func() string {
		return strings.Join(runArgs(App{Name: "a"}, s, "kutu-", "n", "img", false, 0), " ")
	}
	if !strings.Contains(args(), "-p 127.0.0.1:8100:80") {
		t.Error("varsayılan yalnızca localhost olmalı:", args())
	}
	s.Open = true
	if !strings.Contains(args(), "-p 8100:80") {
		t.Error("ağa açık port:", args())
	}
}

func TestPickDigest(t *testing.T) {
	d := []string{"quay.io/x/y@sha256:1", "docker.io/library/postgres@sha256:2"}
	if got := pickDigest("docker.io/library/postgres:17", d); got != d[1] {
		t.Error(got)
	}
	if got := pickDigest("a/b:1", nil); got != "a/b:1" {
		t.Error(got)
	}
}
