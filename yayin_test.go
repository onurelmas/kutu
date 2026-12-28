package main

import (
	"os"
	"testing"
)

// Açılmayan sürümden dönerken hiçbir sürümün klasörü kaybolmamalı
func TestRevertDirs(t *testing.T) {
	for _, fromPrevious := range []bool{false, true} {
		d := t.TempDir()
		cur, old, tmp, keep := d+"/a", d+"/.eski-a", d+"/.gecis-a", d+"/.sakli-a"
		src := d + "/.aday-a"
		put := func(dir, v string) {
			os.MkdirAll(dir, 0700)
			os.WriteFile(dir+"/v", []byte(v), 0600)
		}
		put(cur, "yeni") // açılamayan
		put(old, "saglam")
		if fromPrevious { // "geri" komutu: kaynak "önceki" klasörünün kendisidir
			src = old
		} else {
			put(keep, "daha-eski")
		}
		if err := revertDirs(cur, old, src, tmp, keep); err != nil {
			t.Fatal(err)
		}
		has := func(dir, want string) {
			if b, _ := os.ReadFile(dir + "/v"); string(b) != want {
				t.Error(fromPrevious, dir, "beklenen", want, "bulunan", string(b))
			}
		}
		has(cur, "saglam")
		has(src, "yeni")
		if !fromPrevious {
			has(old, "daha-eski")
		}
	}
}
