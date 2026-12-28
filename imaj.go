package main

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// pinned: hazır imajı özetiyle sabitler. Yayındaki sürüm aynı imaj adını kullanıyorsa
// onun özeti kullanılır; içeriği değişen etiket güncellemeyle kendiliğinden kurulmaz.
func pinned(app string, s Service) (string, error) {
	ref, cur := s.Image, filepath.Join(appsDir, app)
	if old, err := load(cur); err == nil {
		imgs := images(cur, old)
		for i, o := range old.Services {
			if o.Name == s.Name && o.Image == s.Image && strings.Contains(imgs[i], "@") {
				ref = imgs[i]
			}
		}
	}
	return digestOf(ref)
}

// digestOf: imajı çeker ve özetli adını döndürür
func digestOf(ref string) (string, error) {
	if err := podman("pull", ref); err != nil {
		return "", err
	}
	if strings.Contains(ref, "@") {
		return ref, nil
	}
	out, err := exec.Command("podman", "image", "inspect", "-f", "{{range .RepoDigests}}{{.}} {{end}}", ref).Output()
	if err != nil {
		return "", err
	}
	return pickDigest(ref, strings.Fields(string(out))), nil
}

// pickDigest: aynı depoya ait özeti seçer; özet yoksa etiket kalır
func pickDigest(ref string, digests []string) string {
	repo := ref
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		repo = repo[:i]
	}
	for _, d := range digests {
		if strings.HasPrefix(d, repo+"@") {
			return d
		}
	}
	if len(digests) > 0 {
		return digests[0]
	}
	return ref
}
