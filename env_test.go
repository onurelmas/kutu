package main

import (
	"os"
	"testing"
)

func TestEnv(t *testing.T) {
	f := t.TempDir() + "/a.yaml"
	os.WriteFile(f, []byte("web:\n  yalniz_env: true\n  env: {P: gizli}\n"), 0600)
	a := App{Name: "a", Services: []Service{{Name: "web", Domain: "a.com", Env: map[string]string{"P": "", "X": "1"}}}}
	if missingEnv(a) == nil {
		t.Fatal("boş değer fark edilmeli")
	}
	apply(&a, f)
	s := a.Services[0]
	if s.Env["P"] != "gizli" || s.Env["X"] != "1" || s.Domain != "a.com" || missingEnv(a) != nil {
		t.Fatal(s)
	}
}
