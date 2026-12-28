package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	repoDir  = dataDir + "/yedekler"
	repoPass = dataDir + "/yedek.sifre"
	repoConf = dataDir + "/kopia.config"
	stageDir = dataDir + "/yedek-alani"
	backDir  = dataDir + "/geri-alani"
)

func kopia(args ...string) *exec.Cmd { return kopiaAt(repoConf, args...) }

func kopiaAt(conf string, args ...string) *exec.Cmd {
	pw, _ := os.ReadFile(repoPass)
	c := exec.Command("kopia", append(args, "--config-file="+conf)...)
	c.Env = append(os.Environ(), "KOPIA_PASSWORD="+string(pw), "KOPIA_CHECK_FOR_UPDATES=false",
		"KOPIA_CACHE_DIRECTORY="+conf+".onbellek", "KOPIA_LOG_DIR="+dataDir+"/kopia-log")
	c.Stderr = os.Stderr
	return c
}

// repo: depo yoksa rastgele parolayla oluşturur
func repo() error {
	if exists(repoConf) {
		return nil
	}
	if !exists(repoPass) {
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			return err
		}
		if err := os.WriteFile(repoPass, []byte(hex.EncodeToString(b)), 0600); err != nil {
			return err
		}
	}
	verb := "create"
	if exists(filepath.Join(repoDir, "kopia.repository.f")) {
		verb = "connect"
	}
	return kopia("repository", verb, "filesystem", "--path="+repoDir).Run()
}

func volumes(a App) []string {
	var l []string
	for _, s := range a.Services {
		for j := range s.Data {
			l = append(l, fmt.Sprintf("kutu-%s-%s-%d", a.Name, s.Name, slot(s, j)))
		}
	}
	return l
}

func running(a App) []string {
	var l []string
	for _, u := range containers(a) {
		n := u.Name
		out, _ := exec.Command("podman", "inspect", "-f", "{{.State.Running}}", n).Output()
		if strings.TrimSpace(string(out)) == "true" {
			l = append(l, n)
		}
	}
	return l
}

// backup: kodu ve veriyi yedekler. Veri tutarlı olsun diye konteynerler kopyalama
// süresince durur. restart=false ise (yayın öncesi) durmuş bırakır. Kilit çağırandadır.
func backup(app, reason string, restart bool) (stage string, err error) {
	dir := filepath.Join(appsDir, app)
	a, err := load(dir)
	if err != nil {
		return "", err
	}
	if err := repo(); err != nil {
		return "", fmt.Errorf("yedek deposu açılamadı (Kopia kurulu olmayabilir): %w", err)
	}
	stage = filepath.Join(stageDir, app)
	os.RemoveAll(stage)
	if err := os.MkdirAll(filepath.Join(stage, "veri"), 0700); err != nil {
		return "", err
	}
	if out, err := exec.Command("cp", "-a", dir, filepath.Join(stage, "uygulama")).CombinedOutput(); err != nil {
		return "", fmt.Errorf("kod kopyalanamadı: %s", out)
	}
	saved := filepath.Join(stage, "uygulama", ".ayar.yaml") // panel ayarları da yedeğe girer
	os.Remove(saved)
	if b, e := os.ReadFile(settingFile(app)); e == nil {
		if err := os.WriteFile(saved, b, 0600); err != nil {
			return "", err
		}
	}

	if b, e := os.ReadFile(taskFile(app)); e == nil { // zamanlanmış görevler
		if err := os.WriteFile(filepath.Join(stage, "gorev.json"), b, 0600); err != nil {
			return "", err
		}
	}

	// Elle/günlük yedekte veritabanı durdurulmaz, döküm alınır. Güncelleme öncesi
	// (restart=false) konteynerler zaten duracağı için dosyalar kopyalanır.
	dumped := map[string]bool{}
	if restart {
		if dumped, err = dumpAll(a, stage); err != nil {
			return "", err
		}
	}
	up := running(a)
	skip := map[string]bool{}
	if len(dumped) > 0 { // yalnızca dökümü olmayan, verili servisler durur
		all := up
		up = nil
		for _, s := range a.Services {
			name := cname("kutu-", a.Name, s.Name, 0)
			if len(s.Data) > 0 && !dumped[s.Name] && slices.Contains(all, name) {
				up = append(up, name)
			}
			if dumped[s.Name] {
				for j := range s.Data {
					skip[fmt.Sprintf("kutu-%s-%s-%d", a.Name, s.Name, slot(s, j))] = true
				}
			}
		}
	}
	startAgain := func() error {
		var errs []error
		for _, n := range up {
			errs = append(errs, podman("start", n))
		}
		up = nil
		return errors.Join(errs...)
	}
	defer func() {
		if restart || err != nil {
			err = errors.Join(err, startAgain())
		}
	}()
	if len(up) > 0 {
		step(app, "durduruluyor – yedek için kısa süre kapanacak")
	}
	for i := len(up) - 1; i >= 0; i-- {
		if err := podman("stop", up[i]); err != nil {
			return "", err
		}
	}
	step(app, "veriler kopyalanıyor")
	for _, v := range volumes(a) {
		if skip[v] || exec.Command("podman", "volume", "exists", v).Run() != nil {
			continue // döküm alındı ya da servis hiç çalışmamış
		}
		if err := podman("volume", "export", v, "--output", filepath.Join(stage, "veri", v+".tar")); err != nil {
			return "", fmt.Errorf("%s dışa aktarılamadı: %w", v, err)
		}
	}
	if restart { // kopia çalışırken uygulama açık olsun
		step(app, "yeniden başlatılıyor")
		if err := startAgain(); err != nil {
			return "", err
		}
		done("uygulama yeniden başlatıldı")
	}
	step(app, "yedek kaydediliyor")
	c := kopia("snapshot", "create", stage, "--description="+reason)
	c.Stdout = os.Stdout
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("yedek alınamadı: %w", err)
	}
	done("yedek kaydedildi")
	os.WriteFile(lastMark(app), nil, 0600)
	return stage, nil
}

func lastMark(app string) string { return filepath.Join(appsDir, "."+app+".yedek") }

type Snapshot struct {
	ID     string    `json:"id"`
	Time   time.Time `json:"startTime"`
	Reason string    `json:"description"`
	Source struct {
		Path string `json:"path"`
	} `json:"source"`
	App string `json:"app"`
}

func snapshots(app string) ([]Snapshot, error) {
	if err := repo(); err != nil {
		return nil, err
	}
	out, err := kopia("snapshot", "list", "--all", "--json").Output()
	if err != nil {
		return nil, err
	}
	var all, l []Snapshot
	if err := json.Unmarshal(out, &all); err != nil {
		return nil, err
	}
	for _, s := range all {
		s.App = filepath.Base(s.Source.Path)
		if app == "" || s.App == app {
			l = append(l, s)
		}
	}
	return l, nil
}

// restoreData: yedekteki birimleri sıfırdan oluşturur. Konteynerler silinmiş olmalı.
func restoreData(a App, from, stage string) error {
	src := a
	src.Name = from // tar adları yedeği alınan uygulamaya göre
	tars := volumes(src)
	// Dökümden dönecek veritabanı boş bir birimle başlamalı
	for _, s := range a.Services {
		if !exists(dumpFile(stage, s.Name)) {
			continue
		}
		for j := range s.Data {
			v := fmt.Sprintf("kutu-%s-%s-%d", a.Name, s.Name, slot(s, j))
			if exec.Command("podman", "volume", "exists", v).Run() == nil {
				if err := podman("volume", "rm", v); err != nil {
					return err
				}
			}
		}
	}
	for i, v := range volumes(a) {
		tar := filepath.Join(stage, "veri", tars[i]+".tar")
		if !exists(tar) {
			continue
		}
		if exec.Command("podman", "volume", "exists", v).Run() == nil {
			if err := podman("volume", "rm", v); err != nil {
				return err
			}
		}
		if err := podman("volume", "create", v); err != nil {
			return err
		}
		if err := podman("volume", "import", v, tar); err != nil {
			return err
		}
	}
	done("veriler geri yüklendi")
	return nil
}

func fetch(app, id, to string) error {
	l, err := snapshots(app)
	if err != nil {
		return err
	}
	for _, s := range l {
		if s.ID != id {
			continue
		}
		c := kopia("snapshot", "restore", id, to)
		c.Stdout = os.Stdout
		if err := c.Run(); err != nil {
			return fmt.Errorf("yedek açılamadı: %w", err)
		}
		return nil
	}
	return errors.New("bu uygulamaya ait böyle bir yedek yok")
}

// ensureImages: silinmiş imajı yedekteki koddan yeniden hazırlar
func ensureImages(src string, a App, imgs []string) error {
	// parola dosyası derlenen imaja girmesin
	p := filepath.Join(src, secretFile)
	if b, err := os.ReadFile(p); err == nil {
		os.Remove(p)
		defer os.WriteFile(p, b, 0600)
	}
	for i, s := range a.Services {
		if exec.Command("podman", "image", "exists", imgs[i]).Run() == nil {
			continue
		}
		var err error
		if s.Image != "" {
			err = podman("pull", imgs[i]) // kayıtlı özet
		} else {
			err = buildImage(imgs[i], filepath.Join(src, s.Dir))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// restore: uygulamayı (kod + veri) seçilen yedeğe döndürür. Kilit çağırandadır.
func restore(app, id string) error {
	from := filepath.Join(backDir, app)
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
	if err := ensureImages(src, a, images(src, a)); err != nil {
		return err
	}
	cur := filepath.Join(appsDir, app)
	if !exists(cur) {
		return restoreInto(app, a, from)
	}
	stage, err := backup(app, "geri-yukleme-oncesi", false)
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	oldSet, setErr := os.ReadFile(settingFile(app))
	oldTasks, taskErr := os.ReadFile(taskFile(app))
	stopped := exists(stopMark(app))
	if err := remove(cur); err != nil {
		return err
	}
	os.RemoveAll(previous(app))
	if err := os.Rename(cur, previous(app)); err != nil {
		return errors.Join(err, start(cur))
	}
	err = restoreInto(app, a, from)
	if err == nil {
		return nil
	}
	step(app, "geri yükleme başarısız – önceki hale dönülüyor")
	if exists(cur) {
		remove(cur) // yarım kopyada kutu.yaml olmayabilir
		if e := os.RemoveAll(cur); e != nil {
			return errors.Join(err, e)
		}
	}
	if e := os.Rename(previous(app), cur); e != nil {
		return errors.Join(err, e)
	}
	back := errors.Join(putBack(settingFile(app), oldSet, setErr), putBack(taskFile(app), oldTasks, taskErr))
	if b, e := load(cur); e != nil {
		back = errors.Join(back, e)
	} else if e := restoreData(b, b.Name, stage); e != nil {
		back = errors.Join(back, e) // veri eksikken başlatılmaz
		os.WriteFile(stopMark(app), nil, 0600)
	} else {
		back = errors.Join(back, start(cur))
		if stopped {
			for _, u := range containers(b) {
				podman("stop", "--ignore", u.Name)
			}
			back = errors.Join(back, os.WriteFile(stopMark(app), nil, 0600))
		}
	}
	if back != nil {
		return errors.Join(err, fmt.Errorf("önceki hale tam dönülemedi, 'geri-yukleme-oncesi' yedeğini kullan: %w", back))
	}
	return fmt.Errorf("geri yükleme başarısız, önceki hale dönüldü: %w", err)
}

// putBack: dosyayı okunduğu andaki haline getirir (o an yoksa siler)
func putBack(file string, old []byte, readErr error) error {
	if readErr == nil {
		return os.WriteFile(file, old, 0600)
	}
	if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// restoreInto: from altındaki açılmış yedeği kurar. cur klasörü henüz yoktur.
func restoreInto(app string, a App, from string) error {
	src, cur := filepath.Join(from, "uygulama"), filepath.Join(appsDir, app)
	if b, e := os.ReadFile(filepath.Join(src, ".ayar.yaml")); e == nil {
		if err := os.WriteFile(settingFile(app), b, 0600); err != nil {
			return err
		}
		if a, e = load(src); e != nil {
			return e
		}
	}
	step(app, "veriler yedekten geri yükleniyor")
	if err := restoreData(a, a.Name, from); err != nil {
		return fmt.Errorf("veri yüklenemedi: %w", err)
	}
	if out, err := exec.Command("cp", "-a", src, cur).CombinedOutput(); err != nil {
		return fmt.Errorf("kod kopyalanamadı: %s", out)
	}
	if err := moveSecrets(cur); err != nil { // eski yedeklerde parola kutu.yaml'dadır
		return err
	}
	if f := filepath.Join(from, "ayar.yaml"); exists(f) {
		if out, err := exec.Command("cp", "-a", f, settingFile(app)).CombinedOutput(); err != nil {
			return fmt.Errorf("ayarlar geri yüklenemedi: %s", out)
		}
	}
	if b, e := os.ReadFile(filepath.Join(from, "gorev.json")); e == nil {
		if err := os.WriteFile(taskFile(app), b, 0600); err != nil {
			return fmt.Errorf("görevler geri yüklenemedi: %w", err)
		}
	}
	os.Remove(stopMark(app))
	step(app, "geri yüklendi – başlatılıyor")
	return startAndLoad(cur, a, from)
}

// schedule: planlı saatte yedekler, haftada bir doğrular
func schedule() {
	exe, _ := os.Executable()
	tried := map[string]time.Time{} // başarısız iş saatte bir yeniden denenir
	job := func(key, mark string, due time.Time, args ...string) {
		if st, err := os.Stat(mark); (err == nil && st.ModTime().After(due)) || time.Since(tried[key]) < time.Hour {
			return
		}
		tried[key] = time.Now()
		if out, err := exec.Command(exe, args...).CombinedOutput(); err != nil {
			log.Printf("%s: %s", key, out)
			alert(key+" başarısız", "Ayrıntı panelde ve servis günlüğünde.")
		}
	}
	for {
		time.Sleep(time.Minute)
		entries, _ := os.ReadDir(appsDir)
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				job(e.Name()+" yedeği", lastMark(e.Name()), lastDue(time.Now()), "yedekle", e.Name())
			}
		}
		if exists(repoConf) {
			job("Yedek doğrulama", verifyMark, time.Now().AddDate(0, 0, -7), "dogrula")
		}
	}
}
