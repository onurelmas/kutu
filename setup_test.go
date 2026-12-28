package main

import (
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"
)

// Kurulum yalnızca pencere açıkken, aynı kaynaktan ve kurulu değilken kabul edilir
func TestSetupWindow(t *testing.T) {
	oldW, oldP := windowFile, passFile
	defer func() { windowFile, passFile = oldW, oldP }()
	dir := t.TempDir()
	windowFile, passFile = dir+"/pencere", dir+"/parola"
	allowed := func(origin string) bool {
		r := httptest.NewRequest("POST", "https://kutu.example/api/kurulum", nil)
		r.Header.Set("Origin", origin)
		return setupAllowed(httptest.NewRecorder(), r)
	}
	open := func(d time.Duration) {
		os.WriteFile(windowFile, []byte(strconv.FormatInt(time.Now().Add(d).Unix(), 10)), 0600)
	}
	if allowed("https://kutu.example") {
		t.Fatal("pencere yokken kabul edildi")
	}
	open(-time.Minute)
	if allowed("https://kutu.example") {
		t.Fatal("süresi dolmuş pencere kabul edildi")
	}
	open(time.Minute)
	if !allowed("https://kutu.example") || allowed("https://baska.example") {
		t.Fatal("kaynak denetimi hatalı")
	}
	os.WriteFile(passFile, []byte("x"), 0600)
	if allowed("https://kutu.example") {
		t.Fatal("kurulu panelde kabul edildi")
	}
}
