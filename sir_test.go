package main

import (
	"os"
	"strings"
	"testing"
)

func TestSecrets(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/kutu.yaml", []byte("ad: x\nservisler:\n- ad: db\n  imaj: p\n  env: {DB_PASSWORD: cokgizli, MODE: acik}\n"), 0600)
	if err := moveSecrets(d); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(d + "/kutu.yaml")
	if strings.Contains(string(b), "cokgizli") {
		t.Error("parola kodda kaldı")
	}
	a, err := load(d)
	if err != nil || a.Services[0].Env["DB_PASSWORD"] != "cokgizli" || a.Services[0].Env["MODE"] != "acik" {
		t.Fatal(err, a)
	}
	args := strings.Join(runArgs(a, a.Services[0], "kutu-", "n", "img", false, 0), " ")
	if strings.Contains(args, "cokgizli") || !strings.Contains(args, "--secret kutu-x-db.DB_PASSWORD,type=env,target=DB_PASSWORD") {
		t.Error(args)
	}
	e, _ := execArgs(a.Services[0], nil, "c", "true")
	if strings.Contains(strings.Join(e, " "), "cokgizli") {
		t.Error("parola komut satırında")
	}
}
