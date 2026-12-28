package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewAddress(t *testing.T) {
	for _, c := range []struct {
		old, oldDomain string
		oldPort        int
		domain         string
		port           int
		want           string
	}{
		{"http://localhost:8100", "", 8100, "", 8300, "http://localhost:8300"},
		{"http://baba.localhost", "baba.localhost", 8100, "", 8300, "http://localhost:8300"},
		{"http://baba.localhost", "baba.localhost", 8100, "yeni.localhost", 8100, "http://yeni.localhost"},
		{"http://baba.localhost", "baba.localhost", 8100, "baba.localhost", 8300, "http://baba.localhost"},
		{"http://localhost:8100", "baba.localhost", 8100, "baba.localhost", 8300, "http://localhost:8300"},
	} {
		if got := newAddress(c.old, c.oldDomain, c.oldPort, c.domain, c.port); got != c.want {
			t.Error(c, got)
		}
	}
}

func TestTrustedImage(t *testing.T) {
	d := "docker.io/library/mariadb:11.8"
	if !trustedImage(d, d) || !trustedImage(d, "docker.io/library/mariadb@sha256:ab") {
		t.Error("kendi imajı reddedildi")
	}
	if trustedImage(d, "docker.io/kotu/mariadb@sha256:ab") || trustedImage(d, "localhost/kutu/x-db:1") {
		t.Error("başka imaj kabul edildi")
	}
}

func TestSnapshotZip(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "veri"), 0700)
	os.WriteFile(filepath.Join(dir, "veri", "db-0.tar"), []byte("veri"), 0600)
	os.WriteFile(filepath.Join(dir, manifestName), []byte("surum: 1\n"), 0600)
	out := filepath.Join(t.TempDir(), "a.zip")
	if err := writeZip(dir, out); err != nil {
		t.Fatal(err)
	}
	r, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if !isSnapshot(r.File) || len(r.File) != 3 {
		t.Error("anlık yedek tanınmadı")
	}
	to := t.TempDir()
	if err := unzip(out, to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(to, "veri", "db-0.tar")); string(b) != "veri" {
		t.Error("veri değişti")
	}
}

func TestAuditHidesSecrets(t *testing.T) {
	form := map[string]string{"ad": "baba", "yeni": "cok-gizli", "anahtar": "cok-gizli"}
	get := func(k string) string { return form[k] }
	for _, c := range [][2]string{{"/api/parola", ""}, {"/api/guvenlik", "parola"}, {"/api/guvenlik", "2fa-ac"}, {"/api/guvenlik", "ice-aktar"}} {
		form["islem"] = c[1]
		if c[1] == "ice-aktar" {
			form["yeni"] = "/mnt/yedek" // klasör yolu gizli değil, anahtar gizli
		}
		if d := auditDetail(c[0], get); strings.Contains(d, "gizli") {
			t.Error(c, d)
		}
	}
	if d := auditDetail("/api/kopya", get); !strings.Contains(d, "yeni=") {
		t.Error(d)
	}
	for _, c := range [][2]string{{"parola", "ad=baba servis=db yeni=cok gizli"}, {"guvenlik", "islem=parola yeni=gizli BAŞARISIZ"}, {"guvenlik", "islem=ice-aktar yeni=/mnt/x anahtar=gizli"}} {
		if d := scrubDetail(c[0], c[1]); strings.Contains(d, "gizli") {
			t.Error(c, d)
		}
	}
}
