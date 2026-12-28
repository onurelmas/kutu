package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDBPassword(t *testing.T) {
	for _, p := range []string{"Abc123!#$%&()*+", "uzun-parola_[]{}~"} {
		if !dbPassRe.MatchString(p) {
			t.Error("reddedildi:", p)
		}
	}
	for _, p := range []string{"kisa", "tirnak'li-parola", `cift"tirnak-parola`, `ters\bolu-parola`, "bosluk li parola"} {
		if dbPassRe.MatchString(p) {
			t.Error("kabul edildi:", p)
		}
	}
	if q := alterSQL("mariadb", "p", []string{"localhost", "%"}); strings.Count(q, "IDENTIFIED BY 'p'") != 2 {
		t.Error(q)
	}
}

func TestLevels(t *testing.T) {
	for path, want := range map[string]int{
		"/api/komut?komut=baslat": levelFree, "/api/komut?komut=yedekle": levelFree, "/api/komut?komut=durdur": levelOnce,
		"/api/komut?komut=sil": levelOnce, "/api/sinirla": levelFresh, "/api/yukle": levelFresh, "/api/yukle?izin=x": levelOnce,
	} {
		if got := level(httptest.NewRequest("POST", path, nil)); got != want {
			t.Error(path, got)
		}
	}
	permit("s")
	if !usePermit("s") || usePermit("s") {
		t.Error("tek kullanımlık onay")
	}
}
