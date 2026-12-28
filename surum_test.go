package main

import (
	"slices"
	"strings"
	"testing"
)

func veri(d ...string) App {
	return App{Name: "u", Services: []Service{{Name: "web", Data: d}}}
}

// Sıra değişse de her yol kendi birimini almalı; yeni yol başkasının birimini almamalı
func TestAssignSlots(t *testing.T) {
	known := slotMap{}
	known.add(veri("/a", "/b"))
	for _, c := range []struct {
		data []string
		want []int
	}{
		{[]string{"/a", "/b"}, []int{0, 1}},
		{[]string{"/b", "/a/"}, []int{1, 0}},
		{[]string{"/b", "/c"}, []int{1, 2}},
		{[]string{"/c", "/a"}, []int{2, 0}},
	} {
		s := assignSlots(veri(c.data...), known, nil).Services[0]
		for j, w := range c.want {
			if slot(s, j) != w {
				t.Error(c.data, "beklenen", c.want, "bulunan", s.Slots)
				break
			}
		}
	}
	busy := func(v string) bool { return v == "kutu-u-web-2" }
	if s := assignSlots(veri("/c"), known, busy).Services[0]; slot(s, 0) != 3 {
		t.Error("duran birime yeni yol bağlandı", s.Slots)
	}
}

func TestDataRisks(t *testing.T) {
	if l := dataRisks(veri("/a", "/b"), veri("/b", "/a", "/c")); len(l) != 0 {
		t.Error("sıra ve ekleme risk sayıldı", l)
	}
	if l := dataRisks(veri("/a", "/b"), veri("/b")); len(l) != 1 {
		t.Error("kaldırılan yol", l)
	}
	next := veri("/a")
	next.Services[0].Name = "site"
	if l := dataRisks(veri("/a"), next); len(l) != 1 {
		t.Error("servis adı değişikliği", l)
	}
}

func TestChangesHidesValues(t *testing.T) {
	old, next := veri("/a"), veri("/a")
	old.Services[0].Env = map[string]string{"API_TOKEN": "eski-gizli", "X": "1"}
	next.Services[0].Env = map[string]string{"API_TOKEN": "yeni-gizli"}
	l := changes(old, next)
	all := strings.Join(l, "\n")
	if strings.Contains(all, "gizli") || len(l) != 2 || !slices.IsSorted(l) {
		t.Error(l)
	}
}

// Güncellemede kurulu ayarlar kalır, yeni eklenenler zip'ten gelir, değerler çıktıya yazılmaz
func TestKeepSettings(t *testing.T) {
	old := App{Name: "u", Services: []Service{{Name: "web", Port: 80, HostPort: 8100, RAM: "1g",
		Env: map[string]string{"API_TOKEN": "eski-gizli"}}}}
	zip := []map[string]any{
		{"ad": "web", "port": 3000, "disport": 9000, "alan": "x.localhost", "ram": "64m",
			"env": map[string]any{"API_TOKEN": "yeni-gizli", "YENI": "1"}},
		{"ad": "isci", "ram": "128m"},
	}
	kept := strings.Join(keepSettings(old, zip), "\n")
	env := zip[0]["env"].(map[string]any)
	if zip[0]["disport"] != 8100 || zip[0]["port"] != 3000 || zip[0]["ram"] != "1g" || zip[0]["alan"] != nil {
		t.Error("ayarlar korunmadı", zip[0])
	}
	if env["API_TOKEN"] != "eski-gizli" || env["YENI"] != "1" || zip[1]["ram"] != "128m" {
		t.Error("değişkenler", env, zip[1])
	}
	if strings.Contains(kept, "gizli") || !strings.Contains(kept, "API_TOKEN") {
		t.Error(kept)
	}
}
