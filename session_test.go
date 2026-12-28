package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestSession(t *testing.T) {
	passFile = t.TempDir() + "/p"
	totpFile, logFile = t.TempDir()+"/t", t.TempDir()+"/log"
	set := func(p string) {
		h, _ := bcrypt.GenerateFromPassword([]byte(p), bcrypt.MinCost)
		os.WriteFile(passFile, h, 0600)
	}
	set("dogru-parola")
	do := func(h http.HandlerFunc, method, path, ip, body string, c *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://kutu"+path, strings.NewReader(body))
		r.RemoteAddr = ip + ":1"
		r.Header.Set("Origin", "https://kutu")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	in := func(ip, p string) *httptest.ResponseRecorder {
		return do(login, "POST", "/giris", ip, "parola="+p, nil)
	}
	api := guard(func(http.ResponseWriter, *http.Request) {})
	code := func(c *http.Cookie) int { return do(api, "GET", "/api/x", "1.1.1.1", "", c).Code }

	c := in("1.1.1.1", "dogru-parola").Result().Cookies()[0]
	if code(c) != 200 {
		t.Fatal("giriş")
	}
	do(logout, "POST", "/cikis", "1.1.1.1", "", c)
	if code(c) != 401 {
		t.Fatal("çıkış")
	}
	c = in("1.1.1.1", "dogru-parola").Result().Cookies()[0]
	sessions[c.Value].last = time.Now().Add(-idleLimit - time.Minute)
	if code(c) != 401 {
		t.Fatal("boşta kalma")
	}
	c = in("1.1.1.1", "dogru-parola").Result().Cookies()[0]
	set("yeni-parola")
	if code(c) != 401 {
		t.Fatal("parola değişimi")
	}
	for range maxFails {
		in("2.2.2.2", "yanlis")
	}
	if in("2.2.2.2", "yeni-parola").Code != 429 || in("3.3.3.3", "yeni-parola").Code != 200 {
		t.Fatal("deneme sınırı")
	}
}

func TestTOTP(t *testing.T) {
	// RFC 6238 örneği
	if c := totpCode([]byte("12345678901234567890"), 1); c != "287082" {
		t.Fatal(c)
	}
	totpFile, lastStep = t.TempDir()+"/t", 0
	if !checkTOTP("") {
		t.Fatal("kapalıyken geçmeli")
	}
	key := []byte("12345678901234567890")
	os.WriteFile(totpFile, []byte(b32.EncodeToString(key)), 0600)
	code := totpCode(key, time.Now().Unix()/30)
	if checkTOTP("") || checkTOTP("abc") || !checkTOTP(code) || checkTOTP(code) {
		t.Fatal("kod denetimi veya tekrar kullanım")
	}
}
