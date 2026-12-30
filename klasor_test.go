package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFolders(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ok, secret := dir+"/dosyalar", dir+"/gizli"
	os.Mkdir(ok, 0700)
	os.Mkdir(secret, 0700)
	os.Symlink(secret, dir+"/bag")
	closed := append([]string{secret}, closedDirs...)

	got, err := parseFolders(ok+":/data/dosyalar:rw", []string{"/var/www/html"}, closed)
	if err != nil || len(got) != 1 || got[0] != ok+":/data/dosyalar:rw" {
		t.Fatal(got, err)
	}
	for _, bad := range []string{
		"/:/data", "/etc:/data", "/var:/data", "/var/lib:/data", secret + ":/data",
		dir + "/bag:/data", dir + ":/data", ok + ":/", ok + ":/var/www", ok + ":/var/www/html/x",
		ok + ":/a;" + ok + ":/a", "goreli:/a", ok + ":/a:x", dir + "/yok:/a",
	} {
		if _, err := parseFolders(bad, []string{"/var/www/html"}, closed); err == nil {
			t.Error("kabul edilmemeliydi:", bad)
		}
	}
	a := folderArgs(Service{Folders: []string{ok + ":/a:rw"}}, true)
	if len(a) != 2 || a[1] != ok+":/a:ro" {
		t.Error("deneme çalıştırması salt okunur olmalı:", a)
	}
}
