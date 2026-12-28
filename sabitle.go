package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// pinFrom: FROM satırlarındaki etiketli imajları resolve'un döndürdüğü özetli adla değiştirir.
// Değişkenli, --platform'lu, scratch ve önceki aşamaya dayanan satırlara dokunmaz.
func pinFrom(text string, resolve func(string) (string, error)) (string, error) {
	lines := strings.Split(text, "\n")
	stages := map[string]bool{"scratch": true}
	for i, line := range lines {
		f := strings.Fields(line)
		if len(f) < 2 || !strings.EqualFold(f[0], "FROM") || strings.HasPrefix(f[1], "-") {
			continue
		}
		ref := f[1]
		skip := stages[strings.ToLower(ref)] || strings.ContainsAny(ref, "$@")
		if len(f) >= 4 && strings.EqualFold(f[2], "AS") {
			stages[strings.ToLower(f[3])] = true
		}
		if skip {
			continue
		}
		full, err := resolve(ref)
		if err != nil {
			return "", fmt.Errorf("temel imaj %q: %w", ref, err)
		}
		lines[i] = strings.Replace(line, ref, full, 1)
	}
	return strings.Join(lines, "\n"), nil
}

// pinBuild: derlemeden önce koddaki Containerfile ya da Dockerfile'ı sabitler.
// Sabitlenen dosya uygulama klasöründe kaldığı için geri yükleme aynı imajı kullanır.
func pinBuild(dir string) error {
	for _, name := range []string{"Containerfile", "Dockerfile"} {
		file := filepath.Join(dir, name)
		b, err := os.ReadFile(file)
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		out, err := pinFrom(string(b), digestOf)
		if err != nil {
			return err
		}
		return os.WriteFile(file, []byte(out), 0600)
	}
	return nil // eksik dosyayı podman build bildirir
}
