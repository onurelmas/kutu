package main

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const offsiteFile = dataDir + "/dis-hedef"

func hostPort(s Service) int {
	if s.HostPort > 0 {
		return s.HostPort
	}
	return s.Port
}

func usedPorts() map[int]bool {
	m := map[int]bool{8443: true}
	dirs, _ := filepath.Glob(filepath.Join(appsDir, "*"))
	for _, d := range dirs {
		if a, err := load(d); err == nil {
			for _, s := range a.Services {
				m[hostPort(s)] = true
			}
		}
	}
	return m
}

func freePort(from int, used map[int]bool) (int, error) {
	for p := max(from+1, 1024); p <= 65535; p++ {
		if used[p] {
			continue
		}
		if l, err := net.Listen("tcp", fmt.Sprintf(":%d", p)); err == nil {
			l.Close()
			used[p] = true
			return p, nil
		}
	}
	return 0, errors.New("boş port bulunamadı")
}

// copyRestore: yedeği yeni adla, ayrı veri ve portlarla açar. Kilit çağırandadır.
func copyRestore(app, id, name string) error {
	if !nameRe.MatchString(app) || !nameRe.MatchString(name) {
		return errors.New("geçersiz uygulama adı (küçük harf, rakam, tire)")
	}
	cur := filepath.Join(appsDir, name)
	if exists(cur) || exists(candidate(name)) {
		return errors.New("bu adda bir uygulama zaten var")
	}
	from := filepath.Join(backDir, name)
	os.RemoveAll(from)
	defer os.RemoveAll(from)
	if err := fetch(app, id, from); err != nil {
		return err
	}
	src := filepath.Join(from, "uygulama")
	a, err := load(src)
	if err != nil {
		return err
	}
	apply(&a, filepath.Join(src, ".ayar.yaml")) // yedekteki panel ayarları
	imgs := images(src, a) // ad değişmeden önce hesaplanmalı
	if err := ensureImages(src, a, imgs); err != nil {
		return err
	}
	old := a
	a.Name = name
	for _, v := range volumes(a) {
		if exec.Command("podman", "volume", "exists", v).Run() == nil {
			return fmt.Errorf("%s birimi zaten var, başka bir ad seç", v)
		}
	}
	if err := nameClash(a); err != nil {
		return err
	}
	used := usedPorts()
	a.Services = append([]Service(nil), a.Services...)
	for i := range a.Services {
		s := &a.Services[i]
		s.Domain, s.Links = "", nil // kopya, asıl uygulamanın adını ve bağlantılarını almaz
		if s.Port == 0 {
			continue
		}
		if s.HostPort, err = freePort(hostPort(*s), used); err != nil {
			return err
		}
		fmt.Println(s.Name, "portu:", s.HostPort)
	}
	for file, v := range map[string]any{"kutu.yaml": a, ".imajlar.yaml": imgs} {
		b, err := yaml.Marshal(v)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(src, file), b, 0600); err != nil {
			return err
		}
	}
	os.Remove(filepath.Join(src, secretFile))
	if err := moveSecrets(src); err != nil {
		return err
	}
	if err := restoreData(a, old.Name, from); err != nil {
		return err
	}
	os.Remove(filepath.Join(src, ".ayar.yaml")) // ayarlar artık kopyanın kutu.yaml'ında
	if out, err := exec.Command("cp", "-a", src, cur).CombinedOutput(); err != nil {
		return fmt.Errorf("kod kopyalanamadı: %s", out)
	}
	return startAndLoad(cur, a, from)
}

func syncTo(p string) error {
	return kopia("repository", "sync-to", "filesystem", "--path="+p).Run()
}

// testDir: yol kullanılabilir ve yazılabilir mi
func testDir(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", errors.New("tam yol ver, örneğin /mnt/d/kutu-yedek")
	}
	p = filepath.Clean(p)
	if strings.ContainsAny(p, "*?[") {
		m, _ := filepath.Glob(p)
		return "", fmt.Errorf("yolda * veya ? kullanılamaz, gerçek klasör adını yaz. Eşleşenler: %s", strings.Join(m, ", "))
	}
	if err := os.MkdirAll(p, 0700); err != nil {
		return "", fmt.Errorf("klasör oluşturulamadı: %w", err)
	}
	probe, err := os.CreateTemp(p, ".kutu-deneme-*")
	if err != nil {
		return "", fmt.Errorf("klasöre yazılamıyor: %w", err)
	}
	probe.Close()
	return p, os.Remove(probe.Name())
}

// setOffsite: hedef ancak yazılabildiği ve ilk aktarım başarılı olduğu zaman kaydedilir
func setOffsite(p string) error {
	p, err := testDir(p)
	if err != nil {
		return err
	}
	if err := repo(); err != nil {
		return err
	}
	if err := openOffsite(p); err != nil {
		return fmt.Errorf("hedef kaydedilmedi: %w", err)
	}
	return os.WriteFile(offsiteFile, []byte(p), 0600)
}

// importRepo: başka sunucudan getirilen yedek deposunu devralır
func importRepo(p string) error {
	entries, _ := os.ReadDir(appsDir)
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			return errors.New("içe aktarma yalnızca hiç uygulaması olmayan sunucuda yapılır")
		}
	}
	p, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	if p == dataDir || strings.HasPrefix(p, dataDir+"/") {
		return errors.New("Kutu'nun kendi veri klasörü içe aktarılamaz")
	}
	if !exists(filepath.Join(p, "kopia.repository.f")) {
		return errors.New("bu klasörde yedek deposu yok")
	}
	fmt.Print("Eski sunucunun yedek anahtarı: ")
	stty := func(a string) { c := exec.Command("stty", a); c.Stdin = os.Stdin; c.Run() }
	stty("-echo")
	key, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	stty("echo")
	fmt.Println()
	key = strings.TrimSpace(key)
	if err := testRepo(p, key); err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	next := repoDir + ".yeni"
	os.RemoveAll(next)
	if out, err := exec.Command("cp", "-r", p, next).CombinedOutput(); err != nil {
		os.RemoveAll(next)
		return fmt.Errorf("kopyalanamadı: %s", out)
	}
	// Bu sunucunun eski deposu silinmez; anahtarıyla birlikte kenara alınır
	if exists(repoDir) {
		old := repoDir + ".eski-" + time.Now().Format("20060102-150405")
		if err := os.Rename(repoDir, old); err != nil {
			return err
		}
		if b, err := os.ReadFile(repoPass); err == nil {
			if err := os.WriteFile(old+".sifre", b, 0600); err != nil {
				return err
			}
		}
	}
	if err := os.Rename(next, repoDir); err != nil {
		return err
	}
	os.Remove(repoConf)
	if err := os.WriteFile(repoPass, []byte(key), 0600); err != nil {
		return err
	}
	return repo()
}

// cleanImages: hiçbir sürümün kullanmadığı eski Kutu imajlarını siler. Kilit çağırandadır.
func cleanImages() {
	keep := map[string]bool{}
	dirs, _ := filepath.Glob(filepath.Join(appsDir, "*"))
	for _, d := range dirs { // noktalı klasörler (aday, eski) dahil
		if a, err := load(d); err == nil {
			for _, img := range images(d, a) {
				if !strings.Contains(img[strings.LastIndex(img, "/")+1:], ":") {
					img += ":latest"
				}
				keep[img] = true
			}
		}
	}
	out, err := exec.Command("podman", "images", "--format", "{{.Repository}}:{{.Tag}}").Output()
	if err != nil {
		return
	}
	for _, img := range strings.Fields(string(out)) {
		if !strings.HasPrefix(img, "localhost/kutu/") || keep[img] {
			continue
		}
		// süren bir yüklemenin yeni imajına dokunma
		t, err := time.ParseInLocation("20060102-150405", img[strings.LastIndex(img, ":")+1:], time.Local)
		if err == nil && time.Since(t) < time.Hour {
			continue
		}
		exec.Command("podman", "rmi", img).Run() // kullanımdaysa silinmez
	}
}
