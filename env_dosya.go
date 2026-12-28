package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// parseEnv: .env biçimi. Tek satırlık değerler; ${...} genişletmesi yapılmaz.
func parseEnv(text string) (map[string]string, error) {
	m := map[string]string{}
	for n, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || !envKeyRe.MatchString(k) {
			return nil, fmt.Errorf("%d. satır okunamadı", n+1)
		}
		if v != "" && (v[0] == '"' || v[0] == '\'') {
			q, end := v[0], -1
			for i := 1; i < len(v); i++ {
				if v[i] == '\\' && q == '"' {
					i++
				} else if v[i] == q {
					end = i
					break
				}
			}
			if end < 0 {
				return nil, fmt.Errorf("%d. satır: tırnak kapanmıyor (çok satırlı değer desteklenmez)", n+1)
			}
			if rest := strings.TrimSpace(v[end+1:]); rest != "" && !strings.HasPrefix(rest, "#") {
				return nil, fmt.Errorf("%d. satır: tırnaktan sonra fazladan metin", n+1)
			}
			v = v[1:end]
			if q == '"' {
				v = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n").Replace(v)
			}
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		m[k] = v
	}
	return m, nil
}

// importEnv: zip'teki .env değerlerini kutu.yaml'a alır ve dosyaları siler; parolalar
// sonra stripSecrets ile ayrılır, dosya imaja girmez. Kök .env bütün servislere,
// servis klasöründeki .env yalnızca o servise uygulanır. kutu.yaml'daki dolu değer
// korunur. "env_dosyasi: kalsin" yazılırsa hiçbir şeye dokunulmaz.
func importEnv(root string) error {
	yml := filepath.Join(root, "kutu.yaml")
	b, err := os.ReadFile(yml)
	if err != nil {
		return nil // eksik ya da bozuk kutu.yaml'ı load bildirir
	}
	doc := map[string]any{}
	if yaml.Unmarshal(b, &doc) != nil {
		return nil
	}
	if doc["env_dosyasi"] == "kalsin" {
		fmt.Println("UYARI: env_dosyasi: kalsin – .env dosyaları korunmaz, imaja ve yedeklere girebilir")
		return nil
	}
	list, _ := doc["servisler"].([]any)
	used := map[string]bool{}
	changed := false
	read := func(dir string) (map[string]string, error) {
		p := filepath.Join(root, dir, ".env")
		if st, err := os.Lstat(p); err != nil || !st.Mode().IsRegular() {
			return nil, nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		m, err := parseEnv(string(data))
		if err != nil {
			return nil, fmt.Errorf("%s: %w. Dosyayı düzeltin ya da kutu.yaml'a 'env_dosyasi: kalsin' yazın", filepath.Join(dir, ".env"), err)
		}
		used[p] = true
		return m, nil
	}
	for _, item := range list {
		svc, ok := item.(map[string]any)
		if !ok {
			continue
		}
		dir, _ := svc["dizin"].(string)
		if dir != "" && !filepath.IsLocal(dir) {
			return errors.New("kutu.yaml: 'dizin' zip içinde olmalı")
		}
		vars, err := read("")
		if err != nil {
			return err
		}
		own, err := read(dir)
		if err != nil {
			return err
		}
		if vars == nil {
			vars = map[string]string{}
		}
		for k, v := range own {
			vars[k] = v
		}
		env, ok := svc["env"].(map[string]any)
		if !ok {
			if svc["env"] != nil {
				continue // biçim hatasını load bildirir
			}
			env = map[string]any{}
		}
		for k, v := range vars {
			if old := env[k]; v != "" && (old == nil || old == "") {
				env[k], svc["env"], changed = v, env, true
			}
		}
	}
	if changed {
		out, err := yaml.Marshal(doc)
		if err != nil {
			return err
		}
		if err := os.WriteFile(yml, out, 0600); err != nil {
			return err
		}
	}
	for p := range used {
		if err := os.Remove(p); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fmt.Println("→", rel, "içeri alındı ve koddan silindi")
	}
	// Kendiliğinden okunmayan diğer env dosyaları yalnızca bildirilir
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		n := d.Name()
		if !d.IsDir() && strings.HasPrefix(n, ".env") && !strings.HasSuffix(n, "example") && !strings.HasSuffix(n, "sample") {
			rel, _ := filepath.Rel(root, p)
			fmt.Printf("UYARI: %q içeri alınmadı; parola içeriyorsa zip'ten çıkarın\n", rel)
		}
		return nil
	})
}
