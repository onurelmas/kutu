package main

import (
	"strings"
	"testing"
)

func TestLimits(t *testing.T) {
	has := func(s Service, want string) bool {
		a := App{Name: "a", Services: []Service{s}}
		return strings.Contains(strings.Join(runArgs(a, s, "kutu-", "n", "img", false, 0), " "), want)
	}
	if !has(Service{Name: "db", Data: []string{"/d"}}, "--stop-timeout 120") || !has(Service{Name: "db", Stop: 300}, "--stop-timeout 300") {
		t.Error("kapanma süresi")
	}
	d := Service{Name: "web"}
	for _, w := range []string{"--memory 512m", "--pids-limit 512", "no-new-privileges", "--cap-drop NET_RAW"} {
		if !has(d, w) {
			t.Error(w)
		}
	}
	l := Service{Name: "web", RAM: "64m", Procs: 20, Restrict: "gevsek"}
	if !has(l, "--memory 64m") || !has(l, "--pids-limit 20") || has(l, "cap-drop") || has(l, "no-new-privileges") {
		t.Error("gevşek kısıt veya özel sınır")
	}
}
