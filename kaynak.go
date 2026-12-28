package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

var ramRe = regexp.MustCompile(`^([0-9]{1,6})([mg])$`)

// parseLimits: boş değer "kutu.yaml ya da varsayılan" demektir
func parseLimits(ram, cpu, warn string, hostMB int, cores int) (string, float64, int, error) {
	ram = strings.ToLower(strings.TrimSpace(ram))
	if ram != "" {
		m := ramRe.FindStringSubmatch(ram)
		if m == nil {
			return "", 0, 0, errors.New("RAM 512m ya da 2g biçiminde yazılmalı")
		}
		n, _ := strconv.Atoi(m[1])
		if m[2] == "g" {
			n *= 1024
		}
		if n < 32 || (hostMB > 0 && n > hostMB) {
			return "", 0, 0, fmt.Errorf("RAM en az 32m, en fazla %dm olabilir", hostMB)
		}
	}
	c := 0.0
	if cpu = strings.ReplaceAll(strings.TrimSpace(cpu), ",", "."); cpu != "" {
		var err error
		c, err = strconv.ParseFloat(cpu, 64)
		if err != nil || !(c == 0 || (c >= 0.1 && c <= float64(cores))) {
			return "", 0, 0, fmt.Errorf("işlemci 0.1 ile %d arasında olmalı", cores)
		}
	}
	w := 0
	if warn = strings.TrimSpace(warn); warn != "" {
		var err error
		w, err = strconv.Atoi(warn)
		if err != nil || w < 0 {
			return "", 0, 0, errors.New("disk uyarısı MB olarak pozitif bir sayı olmalı")
		}
	}
	return ram, c, w, nil
}

// setResources: RAM/CPU değiştiyse konteynerler yeni ayarla yeniden kurulur (veri korunur);
// açılmazsa eski ayara dönülür. Yalnızca disk uyarısı değiştiyse dokunulmaz. Kilit çağırandadır.
func setResources(app, svc, ram, cpu, warn string) error {
	if !nameRe.MatchString(app) || !nameRe.MatchString(svc) {
		return errors.New("geçersiz ad")
	}
	prev := settings(settingFile(app))[svc]
	if ram == "=" {
		ram = prev.RAM
	}
	if cpu == "=" {
		cpu = strconv.FormatFloat(prev.CPU, 'f', -1, 64)
	}
	if warn == "=" {
		warn = strconv.Itoa(prev.DiskWarn)
	}
	_, total := memUsage()
	ram, c, w, err := parseLimits(ram, cpu, warn, int(total>>20), runtime.NumCPU())
	if err != nil {
		return err
	}
	cur, file := filepath.Join(appsDir, app), settingFile(app)
	a, err := load(cur)
	if err != nil {
		return err
	}
	found := false
	for _, s := range a.Services {
		found = found || s.Name == svc
	}
	if !found {
		return errors.New("böyle bir servis yok")
	}
	old, oldErr := os.ReadFile(file)
	m := settings(file)
	v, had := m[svc]
	if !had {
		v.EnvOnly = true // ağ ayarları kutu.yaml'dan gelmeye devam eder
	}
	restart := v.RAM != ram || v.CPU != c
	v.RAM, v.CPU, v.DiskWarn = ram, c, w
	m[svc] = v
	b, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	if !restart {
		if err := os.WriteFile(file, b, 0600); err != nil {
			return err
		}
		fmt.Println("Kaydedildi.")
		return nil
	}
	step(app, "yeni kaynak ayarıyla yeniden kuruluyor")
	for _, n := range running(a) {
		if err := podman("stop", n); err != nil {
			return err
		}
	}
	if err := remove(cur); err != nil {
		return err
	}
	stopped := exists(stopMark(app))
	if err = os.WriteFile(file, b, 0600); err == nil {
		if err = start(cur); err == nil && !stopped {
			err = verify(a, "kutu-")
		}
	}
	if err != nil {
		remove(cur)
		if oldErr == nil {
			os.WriteFile(file, old, 0600)
		} else {
			os.Remove(file)
		}
		err = errors.Join(fmt.Errorf("yeni ayarla açılmadı, eskisine dönüldü: %w", err), start(cur))
	}
	if stopped {
		for _, u := range containers(a) {
			podman("stop", "--ignore", u.Name)
		}
	}
	return err
}

// containerBytes: konteynerin yazdığı katman ve veri birimleri
func containerBytes(app string, u unit) (n int64) {
	out, err := exec.Command("podman", "container", "inspect", "--size", "-f", "{{.SizeRw}}", u.Name).Output()
	if err == nil {
		n, _ = strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	}
	if u.Index > 0 {
		return n
	}
	for j := range u.Svc.Data {
		v := fmt.Sprintf("kutu-%s-%s-%d", app, u.Svc.Name, slot(u.Svc, j))
		out, err := exec.Command("podman", "volume", "inspect", "-f", "{{.Mountpoint}}", v).Output()
		if p := strings.TrimSpace(string(out)); err == nil && p != "" {
			n += dirSize(p)
		}
	}
	return n
}

var (
	overMu sync.Mutex
	over   []string // uyarı eşiğini aşan konteynerler
)

func checkSizes() {
	var l []string
	for _, a := range installed() {
		for _, u := range containers(a) {
			if u.Svc.DiskWarn <= 0 {
				continue
			}
			if mb := containerBytes(a.Name, u) / 1000000; mb > int64(u.Svc.DiskWarn) {
				text := fmt.Sprintf("%s disk kullanımı %d MB (uyarı eşiği %d MB)", u.Name, mb, u.Svc.DiskWarn)
				l = append(l, text)
				alert(u.Name+" disk uyarısı", text)
			}
		}
	}
	overMu.Lock()
	over = l
	overMu.Unlock()
}

func overHeader() string {
	overMu.Lock()
	defer overMu.Unlock()
	return url.PathEscape(strings.Join(over, "; "))
}
