package main

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestTemplates(t *testing.T) {
	for _, k := range []string{"nginx", "torrent", "postgres", "mariadb"} {
		f, ok := templateFiles(k, "x", `p:"a#'ss-uzun`, 8100)
		var a App
		if !ok || yaml.Unmarshal([]byte(f["kutu.yaml"]), &a) != nil || a.Name != "x" || len(a.Services) != 1 {
			t.Error(k)
		}
	}
}
