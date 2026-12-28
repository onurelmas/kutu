package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseEnv(t *testing.T) {
	m, err := parseEnv("# not\nexport A=1\r\nB=\"iki # \\\"x\\\"\" # yorum\nC='a\\nb'\nD=x #y\nE=a#b\nF=\n")
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"A": "1", "B": `iki # "x"`, "C": `a\nb`, "D": "x", "E": "a#b", "F": ""} {
		if m[k] != want {
			t.Errorf("%s: %q", k, m[k])
		}
	}
	for _, bad := range []string{"A", "1A=2", "K=\"açık", "K='a'b"} {
		if _, err := parseEnv(bad); err == nil {
			t.Error("kabul edildi:", bad)
		}
	}
}

func TestImportEnv(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/kutu.yaml", []byte("ad: x\nservisler:\n- ad: web\n  env: {MODE: sabit, DB_PASSWORD: \"\"}\n"), 0600)
	os.WriteFile(d+"/.env", []byte("MODE=dosya\nDB_PASSWORD=cokgizli\nEXTRA=1\n"), 0600)
	if err := importEnv(d); err != nil {
		t.Fatal(err)
	}
	if exists(d + "/.env") {
		t.Error(".env silinmedi")
	}
	if err := moveSecrets(d); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(d + "/kutu.yaml")
	if strings.Contains(string(b), "cokgizli") {
		t.Error("parola kodda kaldı")
	}
	a, err := load(d)
	if err != nil {
		t.Fatal(err)
	}
	e := a.Services[0].Env
	if e["MODE"] != "sabit" || e["DB_PASSWORD"] != "cokgizli" || e["EXTRA"] != "1" {
		t.Error(e)
	}
}

func TestSweep(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/kutu-eski.zip", nil, 0600)
	os.WriteFile(d+"/kutu-yeni.zip", nil, 0600)
	past := time.Now().Add(-7 * time.Hour)
	os.Chtimes(d+"/kutu-eski.zip", past, past)
	sweep(d+"/kutu-*.zip", 6*time.Hour)
	if exists(d+"/kutu-eski.zip") || !exists(d+"/kutu-yeni.zip") {
		t.Error("yalnızca eski dosya silinmeli")
	}
}

func TestKeepCert(t *testing.T) {
	d := t.TempDir()
	c, k := d+"/c.crt", d+"/c.key"
	if keepCert(c, time.Now()) {
		t.Error("olmayan sertifika")
	}
	old := dataDirForCert
	dataDirForCert = d
	defer func() { dataDirForCert = old }()
	if err := writeCert(c, k, "localhost"); err != nil {
		t.Fatal(err)
	}
	if !keepCert(c, time.Now()) || keepCert(c, time.Now().AddDate(2, 0, -10)) {
		t.Error("bitimine 30 günden az kalınca yenilenmeli")
	}
	os.WriteFile(c, []byte("kullanıcının dosyası"), 0600)
	if !keepCert(c, time.Now().AddDate(5, 0, 0)) {
		t.Error("tanınmayan dosyaya dokunulmamalı")
	}
}
