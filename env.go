package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// envKeys: yalnızca adlar; değerler panele hiç gönderilmez
func envKeys(s Service) []string {
	var l []string
	for k := range s.Env {
		l = append(l, k)
	}
	slices.Sort(l)
	return l
}

// missingEnv: kutu.yaml'da boş bırakılan değer panelden girilmelidir
func missingEnv(a App) error {
	var l []string
	for _, s := range a.Services {
		for _, k := range envKeys(s) {
			if s.Env[k] == "" {
				l = append(l, s.Name+": "+k)
			}
		}
	}
	if len(l) > 0 {
		return fmt.Errorf("şu değerleri panelde 'değişkenler' bölümünden girip zip'i yeniden yükle (uygulama adı: %s): %s", a.Name, strings.Join(l, ", "))
	}
	return nil
}

// setEnv: değer komut satırında görünmesin diye stdin'den okunur; boş değer paneldekini siler
func setEnv(app, svc, key string) error {
	if !nameRe.MatchString(app) || !nameRe.MatchString(svc) || !envKeyRe.MatchString(key) {
		return errors.New("geçersiz uygulama, servis veya değişken adı")
	}
	b, err := io.ReadAll(io.LimitReader(bufio.NewReader(os.Stdin), 4097))
	if err != nil {
		return err
	}
	value := strings.TrimRight(string(b), "\r\n")
	if len(value) > 4096 || strings.ContainsRune(value, 0) {
		return errors.New("değer çok uzun veya geçersiz")
	}
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	file, cur := settingFile(app), filepath.Join(appsDir, app)
	if a, e := load(cur); e == nil {
		for _, s := range a.Services {
			if s.Name == svc && key == dbKey(s) {
				return errors.New("veritabanı parolası buradan değişmez: uygulama penceresindeki 'root parolası' kutusunu kullanın")
			}
		}
	}
	old, oldErr := os.ReadFile(file)
	m := settings(file)
	v, had := m[svc]
	if !had {
		v.EnvOnly = true // ağ ayarları kutu.yaml'dan gelmeye devam eder
	}
	if v.Env == nil {
		v.Env = map[string]string{}
	}
	if value == "" {
		delete(v.Env, key)
	} else {
		v.Env[key] = value
	}
	m[svc] = v
	out, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	installed := exists(cur)
	if installed {
		if err := remove(cur); err != nil {
			return err
		}
	}
	if err = os.WriteFile(file, out, 0600); err == nil && installed {
		err = start(cur)
		if err != nil { // eski değerlere dön
			remove(cur)
			if oldErr == nil {
				os.WriteFile(file, old, 0600)
			} else {
				os.Remove(file)
			}
			err = errors.Join(err, start(cur))
		}
		if a, e := load(cur); e == nil && exists(stopMark(app)) {
			for _, u := range containers(a) {
				podman("stop", "--ignore", u.Name)
			}
		}
	}
	if err == nil {
		fmt.Println("Kaydedildi:", svc, key)
	}
	return err
}
