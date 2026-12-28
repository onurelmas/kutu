package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFresh(t *testing.T) {
	h := requireFresh(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	code := func(path string) int {
		r := httptest.NewRequest("POST", path, nil)
		r.AddCookie(&http.Cookie{Name: cookie, Value: "s"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code("/api/komut?komut=sil") != 403 || code("/terminal") != 403 || code("/api/komut?komut=durdur") != 403 {
		t.Fatal("onaysız geçti")
	}
	if code("/api/komut?komut=baslat") != 200 {
		t.Fatal("başlatma kod istememeli")
	}
	elevate("s")
	if code("/api/sinirla") != 200 || code("/api/komut?komut=sil") != 403 {
		t.Fatal("süreli onay yalnızca ayarlara yetmeli")
	}
	permit("s")
	if code("/api/komut?komut=sil") != 200 || code("/api/komut?komut=sil") != 403 {
		t.Fatal("onay tek kullanımlık olmalı")
	}
}
