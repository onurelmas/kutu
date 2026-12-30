package main

import (
	"archive/zip"
	"encoding/json"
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

const appsDir = "/var/lib/kutu/apps"
const maxSize = 500 << 20 // zip açılınca en fazla 500 MB

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)

type Service struct {
	Name     string            `yaml:"ad"`
	Image    string            `yaml:"imaj"`  // boşsa Dockerfile derlenir
	Dir      string            `yaml:"dizin"` // Dockerfile klasörü
	Port     int               `yaml:"port"`
	HostPort int               `yaml:"disport,omitempty"` // dışarıdaki port, boşsa port
	RAM      string            `yaml:"ram"`
	CPU      float64           `yaml:"cpu"`
	Data     []string          `yaml:"veri"`
	Dump     string            `yaml:"dokum,omitempty"`     // postgres veya mariadb: durdurmadan yedek
	Slots    []int             `yaml:"birimsira,omitempty"` // veri klasörlerinin birim numaraları; sunucu yazar
	Env      map[string]string `yaml:"env"`
	Domain   string            `yaml:"alan,omitempty"`  // 80/443 portunda bu adla yayınlanır
	Links    []string          `yaml:"bagli,omitempty"` // ağına bağlanılacak diğer uygulamalar
	Count    int               `yaml:"adet,omitempty"`  // tanımlıysa dengeleyiciden geçer
	Health   string            `yaml:"saglik"`
	Stop     int               `yaml:"kapanma,omitempty"` // durdururken beklenecek saniye
	Procs    int               `yaml:"surec,omitempty"`   // en fazla süreç sayısı
	Restrict string            `yaml:"kisit,omitempty"`   // "gevsek": yetki kısıtlarını kaldırır
	DiskWarn int               `yaml:"-"`                 // MB; aşılınca uyarı (sınır değil)
	Folders  []string          `yaml:"-"`                 // sunucu klasörleri; yalnızca panelden
	Open     bool              `yaml:"-"`                 // ağa açık; yalnızca panelden, zip belirleyemez
}

type App struct {
	Name     string    `yaml:"ad"`
	Services []Service `yaml:"servisler"`
}

func load(dir string) (App, error) {
	var a App
	b, err := os.ReadFile(filepath.Join(dir, "kutu.yaml"))
	if err != nil {
		return a, err
	}
	if err := yaml.Unmarshal(b, &a); err != nil {
		return a, err
	}
	if !nameRe.MatchString(a.Name) || len(a.Services) == 0 {
		return a, errors.New("kutu.yaml: geçerli bir 'ad' ve en az bir servis gerekli")
	}
	mergeSecrets(&a, dir)
	apply(&a, settingFile(a.Name))
	return a, validate(a)
}

// validate: servis tanımları güvenli ve tutarlı mı
func validate(a App) error {
	if !nameRe.MatchString(a.Name) || len(a.Services) == 0 {
		return errors.New("kutu.yaml: geçerli bir 'ad' ve en az bir servis gerekli")
	}
	seen := map[string]bool{}
	for _, s := range a.Services {
		if seen[s.Name] {
			return fmt.Errorf("kutu.yaml: servis adı iki kez kullanılmış: %q", s.Name)
		}
		seen[s.Name] = true
		if s.Slots != nil {
			u := slices.Clone(s.Slots)
			slices.Sort(u)
			if len(u) != len(s.Data) || len(slices.Compact(u)) != len(s.Data) || (len(u) > 0 && u[0] < 0) {
				return fmt.Errorf("servis '%s': birim sırası geçersiz", s.Name)
			}
		}
		for _, d := range s.Data {
			if !dataPath(d) {
				return fmt.Errorf("servis '%s': 'veri' konteyner içinde tam yol olmalı ve ':' içermemeli: %q", s.Name, d)
			}
		}
		if strings.HasPrefix(s.Image, "-") {
			return fmt.Errorf("servis '%s': geçersiz imaj adı", s.Name)
		}
		if s.Domain != "" && !domainRe.MatchString(s.Domain) {
			return fmt.Errorf("servis '%s': geçersiz alan adı", s.Name)
		}
		for _, l := range s.Links {
			if !nameRe.MatchString(l) || l == a.Name {
				return fmt.Errorf("servis '%s': geçersiz bağlantı '%s'", s.Name, l)
			}
		}
		if s.Dump != "" && (dumpers[s.Dump].dump == "" || len(s.Data) == 0) {
			return errors.New("dokum: postgres ya da mariadb olmalı ve servisin veri klasörü bulunmalı")
		}
		if s.Count < 0 || s.Count > 8 || (s.Count > 1 && len(s.Data) > 0) {
			return fmt.Errorf("servis '%s': adet 0-8 olmalı, veri klasörü olan servis çoğaltılamaz", s.Name)
		}
		if !nameRe.MatchString(s.Name) || s.Port < 0 || s.Port > 65535 || hostPort(s) == 8443 || s.HostPort < 0 || s.HostPort > 65535 {
			return fmt.Errorf("kutu.yaml: servis '%s' adı veya portu geçersiz (8443 panelin)", s.Name)
		}
		if s.Dir != "" && !filepath.IsLocal(s.Dir) {
			return errors.New("kutu.yaml: 'dizin' zip içinde olmalı")
		}
	}
	return nil
}

func unzip(src, dst string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	left := int64(maxSize)
	if isSnapshot(r.File) {
		left = maxSnapshot
	}
	for _, f := range r.File {
		if !filepath.IsLocal(f.Name) || f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("güvensiz zip girdisi: %s", f.Name)
		}
		p := filepath.Join(dst, f.Name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(p, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, f.Mode().Perm()|0600)
		if err != nil {
			in.Close()
			return err
		}
		n, err := io.Copy(out, io.LimitReader(in, left+1))
		in.Close()
		out.Close()
		if err != nil {
			return err
		}
		if left -= n; left < 0 {
			return errors.New("zip çok büyük")
		}
	}
	return nil
}

func podman(args ...string) error {
	c := exec.Command("podman", args...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

func upload(file, approval string, picked ...string) error {
	if err := os.MkdirAll(appsDir, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(appsDir, ".yeni-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := unzip(file, tmp); err != nil {
		return err
	}
	// Zip tek bir klasör içeriyorsa onun içine gir
	root := tmp
	if e, _ := os.ReadDir(tmp); len(e) == 1 && e[0].IsDir() {
		root = filepath.Join(tmp, e[0].Name())
	}
	if exists(filepath.Join(root, manifestName)) { // anlık yedek
		var c choice
		json.Unmarshal([]byte(strings.Join(picked, "")), &c) // bozuk seçimi importSnapshot bildirir
		if c.Target != "" {
			return errors.New("yedek zip'i güncellemede kullanılmaz: veriyi onarmak için yedekten geri yükleyin ya da uygulamalar ekranından yeni ad ile kurun")
		}
		return importSnapshot(root, file, approval, strings.Join(picked, ""))
	}
	os.Remove(filepath.Join(root, secretFile)) // zip'ten gelemez
	if err := importEnv(root); err != nil {
		return err
	}
	var c choice
	if j := strings.Join(picked, ""); j != "" {
		if err := json.Unmarshal([]byte(j), &c); err != nil {
			return err
		}
	}
	update := c.Target != "" // yeni mi güncelleme mi: yalnızca yükleme noktası belirler
	if update && !exists(filepath.Join(appsDir, c.Target)) {
		return errors.New("güncellenecek uygulama kurulu değil")
	}
	original := ""
	if err := editManifest(root, func(doc map[string]any, services []map[string]any) {
		original, _ = doc["ad"].(string)
		for _, s := range services {
			delete(s, "birimsira") // zip belirleyemez
		}
		switch {
		case update:
			doc["ad"] = c.Target
		case c.Name != "":
			doc["ad"] = c.Name
		}
	}); err != nil {
		return err
	}
	if update && original != c.Target && c.OtherName != "evet" {
		fmt.Printf("Bu zip %q adını taşıyor, %q güncellenecek. Onay gerekli.\n", original, c.Target)
		return tell("FARKLIAD", map[string]string{"zip": original, "ad": c.Target})
	}
	var a App
	if update {
		if err := keepInstalled(root, c.Target); err != nil {
			return err
		}
		if a, err = load(root); err != nil {
			return err
		}
	} else if approval == "sablon" {
		if a, err = load(root); err != nil {
			return err
		}
		if exists(filepath.Join(appsDir, a.Name)) {
			return errors.New("bu adda bir uygulama zaten var")
		}
	} else {
		var ask bool
		if a, ask, err = newApp(root, c); err != nil || ask {
			return err
		}
	}
	now, nowErr := load(filepath.Join(appsDir, a.Name))
	if err := missingEnv(a); err != nil {
		return err
	}
	if err := portClash(a); err != nil {
		return err
	}
	if err := nameClash(a); err != nil {
		return err
	}
	if !update && approval != "sablon" && c.Leftover != "kullan" && c.Leftover != "arsivle" {
		if l := leftovers(a); len(l) > 0 {
			fmt.Println("Bu ada ait eski veri duruyor:", strings.Join(l, ", "))
			return tell("ESKIVERI", map[string]any{"ad": a.Name, "birimler": l})
		}
	}
	var diff, risks []string
	if update && nowErr == nil {
		diff, risks = changes(now, a), dataRisks(now, a)
	}
	if ok, err := approved(a, file, approval, diff...); err != nil || !ok {
		if err == nil && len(risks) > 0 {
			err = tell("VERIRISKI", risks)
		}
		return err
	}
	if len(risks) > 0 && c.Risk != "evet" {
		return fmt.Errorf("veri uyarısı ayrıca onaylanmadı, hiçbir şey değiştirilmedi: %s", strings.Join(risks, "; "))
	}
	// Parolalar derlemeden önce koddan çıkarılır, böylece imaja da girmez
	found, clean, err := stripSecrets(root)
	if err != nil {
		return err
	}
	if len(found) > 0 {
		if err := os.WriteFile(filepath.Join(root, "kutu.yaml"), clean, 0600); err != nil {
			return err
		}
	}
	// Kurulu veritabanının parolası zip'teki değerle ezilmez
	if now, e := load(filepath.Join(appsDir, a.Name)); e == nil {
		for _, o := range now.Services {
			if k := dbKey(o); k != "" && len(o.Data) > 0 && found[o.Name][k] != "" {
				found[o.Name][k] = o.Env[k]
			}
		}
	}
	// Her yükleme ayrı etiketli imaj üretir; yayındaki sürüme dokunulmaz
	tag := time.Now().Format("20060102-150405")
	imgs := make([]string, len(a.Services))
	for i, s := range a.Services {
		if s.Image != "" {
			imgs[i], err = pinned(a.Name, s)
		} else {
			imgs[i] = "localhost/kutu/" + a.Name + "-" + s.Name + ":" + tag
			if err = pinBuild(filepath.Join(root, s.Dir)); err == nil {
				err = buildImage(imgs[i], filepath.Join(root, s.Dir))
			}
		}
		if err != nil {
			return fmt.Errorf("%s hazırlanamadı: %w", s.Name, err)
		}
	}
	b, err := yaml.Marshal(imgs)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, ".imajlar.yaml"), b, 0600); err != nil {
		return err
	}
	if err := writeSecrets(root, found); err != nil {
		return err
	}
	if err := trial(a, imgs); err != nil {
		return err
	}
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	defer cleanImages()
	if exists(filepath.Join(appsDir, a.Name)) != update {
		return errors.New("uygulamanın durumu yükleme sırasında değişti, zip'i yeniden yükleyin")
	}
	known := knownSlots(a.Name)
	if !update && c.Leftover == "arsivle" {
		for _, v := range leftovers(a) {
			if err := saveLeftover(v); err != nil {
				return err
			}
		}
		if err := os.Remove(filepath.Join(slotDir, a.Name+".yaml")); err != nil && !os.IsNotExist(err) {
			return err
		}
		known = slotMap{}
	}
	slotted := assignSlots(a, known, volumeExists)
	if err := editManifest(root, func(_ map[string]any, services []map[string]any) {
		for i, s := range slotted.Services {
			if s.Slots != nil {
				services[i]["birimsira"] = s.Slots
			}
		}
	}); err != nil {
		return err
	}
	os.RemoveAll(candidate(a.Name))
	if err := os.Rename(root, candidate(a.Name)); err != nil {
		return err
	}
	if exists(filepath.Join(appsDir, a.Name)) {
		fmt.Println("Yeni sürüm hazır, onay bekliyor:", a.Name)
		return nil
	}
	if err := activate(a.Name, candidate(a.Name)); err != nil {
		return err
	}
	fmt.Println("Hazır:", a.Name)
	return nil
}

func restoreCommand(app, id string) error {
	if !nameRe.MatchString(app) {
		return errors.New("geçersiz uygulama adı")
	}
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	defer clearStep(app)
	if err := restore(app, id); err != nil {
		return err
	}
	fmt.Println("Yedek geri yüklendi:", app)
	return nil
}

func command(cmd, arg string) error {
	if cmd == "yukle" {
		return upload(arg, "")
	}
	if !nameRe.MatchString(arg) {
		return errors.New("geçersiz uygulama adı")
	}
	if cmd == "yedekler" {
		l, err := snapshots(arg)
		if err != nil {
			return err
		}
		for _, s := range l {
			fmt.Println(s.ID, s.Time.Local().Format("2006-01-02 15:04"), s.Reason)
		}
		return nil
	}
	if cmd == "yeniden-kur" {
		unlock, err := lock()
		if err != nil {
			return err
		}
		defer unlock()
		defer clearStep(arg)
		return rebuild(arg)
	}
	if cmd == "imaj-guncelle" {
		unlock, err := lock()
		if err != nil {
			return err
		}
		defer unlock()
		defer clearStep(arg)
		return updateImages(arg)
	}
	if cmd == "yedekle" {
		unlock, err := lock()
		if err != nil {
			return err
		}
		defer unlock()
		defer clearStep(arg)
		stage, err := backup(arg, "elle-veya-gunluk", true)
		defer os.RemoveAll(stage)
		if err != nil {
			alert(arg+" yedeklenemedi", err.Error())
			return err
		}
		afterBackup(stage, "elle-veya-gunluk")
		return nil
	}
	if cmd == "yayinla" || cmd == "geri" || cmd == "vazgec" {
		unlock, err := lock()
		if err != nil {
			return err
		}
		defer unlock()
		defer clearStep(arg)
		defer cleanImages()
		switch cmd {
		case "yayinla":
			return activate(arg, candidate(arg))
		case "geri":
			return activate(arg, previous(arg))
		}
		if !exists(candidate(arg)) {
			return errors.New("bekleyen sürüm yok")
		}
		if err := os.RemoveAll(candidate(arg)); err != nil {
			return err
		}
		done("yüklenen kod silindi; çalışan sürüm ve veriler değişmedi")
		return nil
	}
	a, err := load(filepath.Join(appsDir, arg))
	if err != nil {
		return err
	}
	verb, ok := map[string]string{"baslat": "start", "durdur": "stop", "log": "logs", "sil": "rm"}[cmd]
	if !ok {
		return errors.New("komutlar: yukle, baslat, durdur, log, sil, liste")
	}
	if verb == "logs" {
		for _, u := range containers(a) {
			fmt.Println("---", u.Name, "---")
			if err := podman("logs", "--tail", "100", u.Name); err != nil {
				return err
			}
		}
		return nil
	}
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	defer clearStep(arg)
	if cmd == "sil" {
		step(a.Name, "siliniyor")
		return deleteApp(a, filepath.Join(appsDir, a.Name))
	}
	if cmd == "durdur" {
		err = os.WriteFile(stopMark(a.Name), nil, 0600)
	} else if err = os.Remove(stopMark(a.Name)); os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		return err
	}
	if cmd == "durdur" {
		step(a.Name, "durduruluyor (veritabanında 2 dakikaya kadar sürebilir)")
	} else {
		step(a.Name, "çalışmıyor – başlatılıyor")
	}
	l := containers(a)
	for i := range l {
		u := l[i]
		if cmd == "durdur" { // ters sırayla durdur
			u = l[len(l)-1-i]
		}
		if cmd == "durdur" {
			if err := stopBox(u.Name, boxLabel(a, u)); err != nil {
				return err
			}
			continue
		}
		if err := podman(verb, u.Name); err != nil {
			fmt.Printf("  ✗ %s başlatılamadı\n", boxLabel(a, u))
			return fmt.Errorf("%s başlatılamadı: %w", boxLabel(a, u), err)
		}
		done("%s başlatıldı", boxLabel(a, u))
	}
	return nil
}
