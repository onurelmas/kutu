package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Parola sayılan değişkenler koddan (kutu.yaml) ayrılır ve konteynere Podman secret ile verilir.
// .sirlar.yaml sürüm klasöründe durur: yedeğe girer, önceki sürüme dönüşle birlikte gider.
const secretFile = ".sirlar.yaml"

var secretRe = regexp.MustCompile(`(?i)(PASSWORD|PASSWD|SECRET|TOKEN|KEY|CREDENTIAL|_PWD$|DSN|DATABASE_URL)`)

type secrets map[string]map[string]string // servis -> ad -> değer

func isSecret(k, v string) bool { return v != "" && envKeyRe.MatchString(k) && secretRe.MatchString(k) }

func readSecrets(dir string) secrets {
	m := secrets{}
	b, _ := os.ReadFile(filepath.Join(dir, secretFile))
	yaml.Unmarshal(b, &m)
	return m
}

func mergeSecrets(a *App, dir string) {
	m := readSecrets(dir)
	for _, s := range a.Services {
		for k, v := range m[s.Name] {
			if old, ok := s.Env[k]; ok && old == "" {
				s.Env[k] = v
			}
		}
	}
}

// stripSecrets: kutu.yaml'daki parolaları ve onlarsız yeni içeriği döndürür; diske yazmaz
func stripSecrets(dir string) (secrets, []byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, "kutu.yaml"))
	if err != nil {
		return nil, nil, err
	}
	var a App
	doc := map[string]any{}
	if err := yaml.Unmarshal(b, &a); err != nil {
		return nil, nil, err
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, nil, err
	}
	list, _ := doc["servisler"].([]any)
	found := secrets{}
	for i, s := range a.Services {
		for k, v := range s.Env {
			if !isSecret(k, v) || i >= len(list) {
				continue
			}
			svc, _ := list[i].(map[string]any)
			env, ok := svc["env"].(map[string]any)
			if !ok {
				return nil, nil, fmt.Errorf("servis '%s': 'env' okunamadı", s.Name)
			}
			env[k] = ""
			if found[s.Name] == nil {
				found[s.Name] = map[string]string{}
			}
			found[s.Name][k] = v
		}
	}
	out, err := yaml.Marshal(doc)
	return found, out, err
}

func writeSecrets(dir string, found secrets) error {
	if len(found) == 0 {
		return nil
	}
	m := readSecrets(dir)
	for svc, env := range found {
		if m[svc] == nil {
			m[svc] = map[string]string{}
		}
		for k, v := range env {
			m[svc][k] = v
		}
	}
	b, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, secretFile), b, 0600)
}

// moveSecrets: kurulu bir sürümdeki parolaları taşır. Önce yeni dosya yazılır, sonra
// kutu.yaml temizlenir; yarıda kesilirse parola kaybolmaz.
func moveSecrets(dir string) error {
	found, clean, err := stripSecrets(dir)
	if err != nil || len(found) == 0 {
		return err
	}
	if err := writeSecrets(dir, found); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "kutu.yaml"), clean, 0600)
}

func createSecrets(container string, s Service) error {
	for k, v := range s.Env {
		if !isSecret(k, v) {
			continue
		}
		name := container + "." + k
		exec.Command("podman", "secret", "rm", name).Run() // eskisi varsa
		c := exec.Command("podman", "secret", "create", name, "-")
		c.Stdin = strings.NewReader(v)
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("parola saklanamadı (%s): %s", k, out)
		}
	}
	return nil
}

func removeSecrets(container string, s Service) {
	for k, v := range s.Env {
		if isSecret(k, v) {
			exec.Command("podman", "secret", "rm", container+"."+k).Run()
		}
	}
}

// execArgs: "podman exec" içinde parolalar da görünsün. Değer komut satırına yazılmaz,
// podman sürecinin ortamından aktarılır.
func execArgs(s Service, opts []string, container string, cmd ...string) (args, env []string) {
	args, env = append([]string{"exec"}, opts...), os.Environ()
	for k, v := range s.Env {
		if isSecret(k, v) {
			args, env = append(args, "-e", k), append(env, k+"="+v)
		}
	}
	return append(append(args, container), cmd...), env
}
