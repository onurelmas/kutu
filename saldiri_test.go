package main

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// Saldırı denemesi 2: zip uygulama klasörünün dışına yazamaz
func TestZipEscape(t *testing.T) {
	d := t.TempDir()
	f, err := os.Create(d + "/a.zip")
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	z.Create("../disari")
	z.Close()
	f.Close()
	if unzip(d+"/a.zip", d+"/ic") == nil || exists(d+"/disari") {
		t.Error("zip dışarı yazdı")
	}
}

// Saldırı denemesi 1: yeniden doğrulama olmadan hassas işlem geçmez
func TestNeedsFresh(t *testing.T) {
	h := requireFresh(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for _, p := range []string{"/api/yukle", "/api/env", "/api/ayarla", "/terminal", "/api/komut?komut=sil", "/api/komut?komut=imaj-guncelle"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", p, nil))
		if w.Code != 403 {
			t.Error("korumasız:", p)
		}
	}
}

// Saldırı denemesi 3: başka kaynaktan gelen istek kabul edilmez
func TestOrigin(t *testing.T) {
	r := httptest.NewRequest("POST", "https://kutu:8443/giris", nil)
	r.Header.Set("Origin", "https://kutu:3000")
	if sameOrigin(r) {
		t.Error("yabancı kaynak")
	}
}
