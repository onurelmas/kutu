package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// kutu.yaml "dokum:" değeri -> konteyner içinde çalışan komutlar.
// Parolalar konteynerin kendi ortam değişkenlerinden okunur, komut satırında görünmez.
const mariaAuth = `export MYSQL_PWD="${MARIADB_ROOT_PASSWORD:-$MYSQL_ROOT_PASSWORD}"; `

var dumpers = map[string]struct{ dump, ready, load string }{
	"postgres": {
		`pg_dumpall --clean --if-exists -U "${POSTGRES_USER:-postgres}"`,
		`pg_isready -q -h 127.0.0.1`,
		`psql -q -o /dev/null -U "${POSTGRES_USER:-postgres}" -d postgres`,
	},
	"mariadb": {
		mariaAuth + `d=$(command -v mariadb-dump || command -v mysqldump); exec "$d" -uroot --all-databases --single-transaction --routines --events --triggers`,
		mariaAuth + `c=$(command -v mariadb || command -v mysql); "$c" -uroot -h127.0.0.1 -e 'select 1' >/dev/null`,
		mariaAuth + `c=$(command -v mariadb || command -v mysql); exec "$c" -uroot`,
	},
}

func dumpFile(stage, svc string) string { return filepath.Join(stage, "dokum", svc+".sql") }

// dumpAll: çalışan veritabanlarından döküm alır; dökümü alınan servisleri döndürür
func dumpAll(a App, stage string) (map[string]bool, error) {
	done := map[string]bool{}
	up := running(a)
	for _, s := range a.Services {
		d, ok := dumpers[s.Dump]
		name := cname("kutu-", a.Name, s.Name, 0)
		if !ok || !slices.Contains(up, name) {
			continue // kapalıysa dosya kopyası zaten tutarlıdır
		}
		step(a.Name, "çalışıyor – "+s.Name+" veritabanı dökümü alınıyor")
		if err := os.MkdirAll(filepath.Join(stage, "dokum"), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(dumpFile(stage, s.Name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return nil, err
		}
		args, env := execArgs(s, nil, name, "sh", "-c", d.dump)
		c := exec.Command("podman", args...)
		c.Env, c.Stdout, c.Stderr = env, f, os.Stderr
		err = c.Run()
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return nil, fmt.Errorf("%s dökümü alınamadı: %w", s.Name, err)
		}
		done[s.Name] = true
	}
	return done, nil
}

// sqlErrors: temiz kurulumda beklenen iki hata dışındakiler
func sqlErrors(out string) (l []string) {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "ERROR") && !strings.Contains(line, "current user cannot be dropped") &&
			!(strings.Contains(line, "role ") && strings.Contains(line, "already exists")) {
			l = append(l, line)
		}
	}
	return
}

func loadDump(name string, s Service, file string) error {
	d := dumpers[s.Dump]
	ready := false
	for i := 0; i < 90 && !ready; i++ {
		time.Sleep(2 * time.Second)
		args, env := execArgs(s, nil, name, "sh", "-c", d.ready)
		c := exec.Command("podman", args...)
		c.Env = env
		ready = c.Run() == nil
	}
	if !ready {
		return errors.New("veritabanı 3 dakikada hazır olmadı")
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	args, env := execArgs(s, []string{"-i"}, name, "sh", "-c", d.load)
	c := exec.Command("podman", args...)
	c.Env, c.Stdin = env, f
	out, err := c.CombinedOutput()
	if l := sqlErrors(string(out)); err != nil || len(l) > 0 {
		return fmt.Errorf("döküm yüklenirken hata: %v %s", err, strings.Join(l[:min(len(l), 5)], "; "))
	}
	return nil
}

// startAndLoad: başlatır; yedekte döküm varsa diğer servisler kapalıyken veritabanına yükler
func startAndLoad(dir string, a App, stage string) error {
	if err := start(dir); err != nil {
		return err
	}
	var dbs []Service
	for _, s := range a.Services {
		if exists(dumpFile(stage, s.Name)) && s.Dump != "" {
			dbs = append(dbs, s)
		}
	}
	if len(dbs) == 0 {
		return nil
	}
	var others []string
	for _, n := range running(a) {
		if !slices.ContainsFunc(dbs, func(s Service) bool { return n == cname("kutu-", a.Name, s.Name, 0) }) {
			others = append(others, n)
			if err := podman("stop", n); err != nil {
				return err
			}
		}
	}
	for _, s := range dbs {
		step(a.Name, s.Name+" veritabanı dökümden yükleniyor")
		if err := loadDump(cname("kutu-", a.Name, s.Name, 0), s, dumpFile(stage, s.Name)); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	for _, n := range others {
		if err := podman("start", n); err != nil {
			return err
		}
	}
	return nil
}
