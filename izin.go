package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// permissions: uygulamanın sunucudan istedikleri. Zip'ten gelen serbest metinler %q ile
// yazılır ki listeye sahte satır eklenemesin.
func permissions(a App) []string {
	var l []string
	for _, s := range a.Services {
		add := func(f string, v ...any) { l = append(l, s.Name+": "+fmt.Sprintf(f, v...)) }
		if s.Image != "" {
			add("hazır imaj %q", s.Image)
		} else {
			add("Dockerfile derlenir (içindeki komutlar sunucuda çalışır)")
		}
		if s.Port > 0 {
			add("port %d (%s)", hostPort(s), map[bool]string{true: "AĞA AÇIK", false: "yalnızca bu bilgisayar"}[s.Open])
		}
		if s.Domain != "" {
			add("alan adı %s (80/443, herkese açık)", s.Domain)
		}
		for _, x := range s.Links {
			add("'%s' uygulamasının ağına bağlanır", x)
		}
		if s.Restrict == "gevsek" {
			add("GÜVENLİK KISITLARI KAPALI (kisit: gevsek)")
		}
		for _, d := range s.Data {
			add("veri klasörü %q", d)
		}
		for _, k := range envKeys(s) {
			add("değişken %q", k)
		}
		if s.RAM != "" {
			add("RAM sınırı %q", s.RAM)
		}
		if s.CPU > 0 {
			add("CPU sınırı %v", s.CPU)
		}
		if s.Procs > 0 {
			add("süreç sınırı %d", s.Procs)
		}
	}
	return l
}

// approvalCode: onay, bu zip dosyasına ve bu izin listesine bağlıdır
func approvalCode(file string, perms []string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	io.WriteString(h, strings.Join(perms, "\n"))
	return hex.EncodeToString(h.Sum(nil)), nil
}

// approved: onaylanmadıysa listeyi yazar ve false döner. Hiçbir şey derlenmeden önce çağrılır.
func approved(a App, file, given string, diff ...string) (bool, error) {
	if given == "sablon" { // Kutu'nun kendi şablonu; panelden bu değer gönderilemez
		return true, nil
	}
	perms := permissions(a)
	code, err := approvalCode(file, append(slices.Clone(perms), diff...))
	if err != nil || given == code {
		return err == nil, err
	}
	var old []string
	if cur, e := load(filepath.Join(appsDir, a.Name)); e == nil {
		old = permissions(cur)
	}
	fmt.Println("Uygulama:", a.Name)
	for _, p := range perms {
		mark := "      "
		if !slices.Contains(old, p) {
			mark = "YENİ  "
		}
		fmt.Println(mark + p)
	}
	if len(diff) > 0 {
		fmt.Println("Kurulu sürüme göre değişiklikler (+ eklenen, - kaldırılan, ~ değişen):")
		for _, d := range diff {
			fmt.Println("  " + d)
		}
	}
	fmt.Println("Henüz hiçbir şey derlenmedi ve çalıştırılmadı.")
	fmt.Println("ONAY:", code)
	return false, nil
}
