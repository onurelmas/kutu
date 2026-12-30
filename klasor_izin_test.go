package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProcessUsers(t *testing.T) {
	in := "Uid:\t0\t0\t0\t0\nGid:\t0\t0\t0\t0\nUid:\t101\t101\t101\t101\nGid:\t101\t101\t101\t101\nUid:\t101\t101\t101\t101\nGid:\t101\t101\t101\t101\n"
	if got := processUsers(in); !slices.Equal(got, []string{"101:101"}) {
		t.Fatal(got)
	}
}

func TestHasSSH(t *testing.T) {
	d := t.TempDir()
	if hasSSH(d) {
		t.Fatal("boş klasör")
	}
	os.MkdirAll(filepath.Join(d, "ali", ".ssh"), 0700)
	if !hasSSH(d) || !hasSSH(filepath.Join(d, "ali")) {
		t.Fatal(".ssh bulunamadı")
	}
}

func TestHasSSHDeepAndHidden(t *testing.T) {
	for _, sub := range []string{"a/b/c/.ssh", ".gizli/x/.ssh"} {
		d := t.TempDir()
		os.MkdirAll(filepath.Join(d, sub), 0700)
		if !hasSSH(d) {
			t.Fatal(sub)
		}
	}
}

func userACL(t *testing.T, path string) bool {
	out, err := exec.Command("getfacl", "-cpn", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(out), "user:4242:")
}

func needACL(t *testing.T) string {
	d := t.TempDir()
	if exec.Command("setfacl", "-m", "u:4243:r", d).Run() != nil {
		t.Skip("ACL desteği yok")
	}
	return d
}

func TestGrantWriteSkipsHiddenAndLinks(t *testing.T) {
	d, outside := needACL(t), t.TempDir()
	os.MkdirAll(d+"/proje/.git", 0755)
	for _, f := range []string{"/proje/kod", "/proje/.env", "/proje/.git/config", "/-tire"} {
		os.WriteFile(d+f, nil, 0644)
	}
	os.Symlink(outside, d+"/proje/bag")
	if err := grantWrite(d, "4242"); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{d: true, d + "/proje": true, d + "/proje/kod": true, d + "/-tire": true,
		d + "/proje/.env": false, d + "/proje/.git": false, d + "/proje/.git/config": false, outside: false} {
		if userACL(t, path) != want {
			t.Error(path, "beklenen", want)
		}
	}
}

func TestGrantWriteRefusesSSH(t *testing.T) {
	d := needACL(t)
	os.MkdirAll(d+"/a/b/.ssh", 0700)
	for _, host := range []string{d, d + "/a/b/.ssh"} {
		if grantWrite(host, "4242") == nil || userACL(t, host) {
			t.Fatal("ACL verilmemeliydi:", host)
		}
	}
}
