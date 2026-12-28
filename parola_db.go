package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Tırnak, ters bölü ve boşluk yok: parola SQL içine güvenle yazılabilsin
var dbPassRe = regexp.MustCompile(`^[!#-&(-\[\]-~]{12,128}$`)
var dbHostRe = regexp.MustCompile(`^[A-Za-z0-9_.%:-]+$`)

// dbKey: veritabanı root parolasını taşıyan değişken
func dbKey(s Service) string {
	keys := map[string][]string{"postgres": {"POSTGRES_PASSWORD"}, "mariadb": {"MARIADB_ROOT_PASSWORD", "MYSQL_ROOT_PASSWORD"}}
	for _, k := range keys[s.Dump] {
		if _, ok := s.Env[k]; ok {
			return k
		}
	}
	return ""
}

func alterSQL(kind, pass string, hosts []string) string {
	q := strings.ReplaceAll(pass, "'", "''")
	if kind == "postgres" {
		return "SET standard_conforming_strings=on;\nALTER ROLE CURRENT_USER PASSWORD '" + q + "';"
	}
	q = "'" + strings.ReplaceAll(strings.ReplaceAll(pass, `\`, `\\`), "'", "''") + "'"
	var l []string
	for _, h := range hosts {
		l = append(l, "'root'@'"+h+"' IDENTIFIED BY "+q)
	}
	return "ALTER USER " + strings.Join(l, ", ") + ";"
}

func dbRun(s Service, box, sql string) (string, error) {
	cmd := mariaAuth + `c=$(command -v mariadb || command -v mysql); exec "$c" -uroot -N -B`
	if s.Dump == "postgres" {
		cmd = `exec psql -qAtX -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-postgres}" -d postgres`
	}
	args, env := execArgs(s, []string{"-i"}, box, "sh", "-c", cmd)
	c := exec.Command("podman", args...)
	c.Env, c.Stdin = env, strings.NewReader(sql+"\n") // parola komut satırında görünmez
	out, err := c.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("veritabanı komutu başarısız: %s", strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// storeDBPassword: yeni parolayı paneldeki ayara ve bütün kurulu sürümlere yazar
func storeDBPassword(app, svc, key, value string) error {
	for _, dir := range []string{filepath.Join(appsDir, app), previous(app), candidate(app)} {
		if !exists(dir) {
			continue
		}
		if err := moveSecrets(dir); err != nil {
			return err
		}
		if err := writeSecrets(dir, secrets{svc: {key: value}}); err != nil {
			return err
		}
	}
	file := settingFile(app)
	m := settings(file)
	if _, ok := m[svc].Env[key]; !ok {
		return nil
	}
	m[svc].Env[key] = value
	b, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(file, b, 0600)
}

// changeDBPassword: yedek alır, parolayı veritabanının içinde değiştirir, sonra kayıtlı
// değeri günceller. Yeni parola standart girişten okunur.
func changeDBPassword(app, svc string) error {
	if !nameRe.MatchString(app) || !nameRe.MatchString(svc) {
		return errors.New("geçersiz ad")
	}
	b, err := io.ReadAll(io.LimitReader(bufio.NewReader(os.Stdin), 200))
	if err != nil {
		return err
	}
	pass := strings.TrimRight(string(b), "\r\n")
	if !dbPassRe.MatchString(pass) {
		return errors.New("parola 12-128 karakter olmalı; boşluk, tırnak, ters bölü ve Türkçe harf kullanılamaz")
	}
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	defer clearStep(app)
	cur := filepath.Join(appsDir, app)
	a, err := load(cur)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(a.Services, func(s Service) bool { return s.Name == svc })
	if i < 0 || dbKey(a.Services[i]) == "" {
		return errors.New("bu serviste değiştirilebilir bir veritabanı parolası yok")
	}
	s, box := a.Services[i], cname("kutu-", app, svc, 0)
	key := dbKey(s)
	old := s.Env[key]
	if !slices.Contains(running(a), box) {
		return errors.New("önce uygulamayı başlatın")
	}
	stage, err := backup(app, "parola-degisimi-oncesi", true)
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	defer afterBackup(stage, "parola-degisimi-oncesi")
	ready := false
	for n := 0; n < 60 && !ready; n++ {
		args, env := execArgs(s, nil, box, "sh", "-c", dumpers[s.Dump].ready)
		c := exec.Command("podman", args...)
		c.Env = env
		if ready = c.Run() == nil; !ready {
			time.Sleep(2 * time.Second)
		}
	}
	if !ready {
		return errors.New("veritabanı hazır değil, parola değiştirilmedi")
	}
	var hosts []string
	if s.Dump == "mariadb" {
		out, err := dbRun(s, box, "SELECT host FROM mysql.user WHERE user='root';")
		if err != nil {
			return err
		}
		for _, h := range strings.Fields(out) {
			if dbHostRe.MatchString(h) {
				hosts = append(hosts, h)
			}
		}
		if len(hosts) == 0 {
			return errors.New("root hesabı bulunamadı")
		}
	}
	step(app, "veritabanında parola değiştiriliyor")
	if _, err := dbRun(s, box, alterSQL(s.Dump, pass, hosts)); err != nil {
		return err
	}
	if err := storeDBPassword(app, svc, key, pass); err != nil {
		now := s
		now.Env = map[string]string{key: pass}
		_, back := dbRun(now, box, alterSQL(s.Dump, old, hosts))
		return errors.Join(fmt.Errorf("parola kaydedilemedi: %w", err), back, storeDBPassword(app, svc, key, old))
	}
	if err := remove(cur); err != nil {
		return err
	}
	if err := start(cur); err != nil {
		return fmt.Errorf("parola değişti ama uygulama açılmadı: %w", err)
	}
	fmt.Println("Parola değiştirildi. Bu veritabanına bağlanan uygulamalardaki parolayı da güncelle.")
	return nil
}
