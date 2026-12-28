package main

// Anlık yedek zip'i: uygulamanın kodu, parolaları, panel ayarları, görevleri ve veri
// birimleri. Kutu'ya yüklenince sıfırdan değil, o anki haliyle kurulur.

import (
	"archive/zip"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

//go:embed sablon/tasi.php
var moveScript string

const (
	manifestName = "kutu-anlik.yaml"
	maxSnapshot  = 20 << 30               // anlık yedek zip'i açılınca en fazla 20 GB
	uploadDir    = dataDir + "/yukleme"   // /tmp bellekte olabilir, büyük zip diske alınır
	exportDir    = dataDir + "/indirme"   // hazırlanan zip'ler, bir saat sonra silinir
	oldDataDir   = dataDir + "/eski-veri" // aynı adlı silinmiş uygulamadan kalan veri
)

type manifest struct {
	Version int      `yaml:"surum"`
	App     string   `yaml:"uygulama"`
	Time    string   `yaml:"tarih"`
	Volumes []string `yaml:"birimler"` // "servis-sıra"; zip'te veri/<ad>.tar
}

// choice: kurulum penceresinde seçilenler
type choice struct {
	Name   string `json:"ad"`
	Port   string `json:"port"`
	Domain string `json:"alan"`
	Title  string `json:"baslik"`
	// yalnızca normal zip için
	Target    string `json:"hedef"`    // güncellenecek uygulama; boşsa yeni kurulum
	OtherName string `json:"farkliad"` // "evet": zip'teki ad hedeften farklı olabilir
	Risk      string `json:"riskli"`   // "evet": veri uyarısı onaylandı
	Leftover  string `json:"eskiveri"` // "kullan" veya "arsivle"
}

func randomHex() (string, error) {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	return hex.EncodeToString(b), err
}

func dataKeys(a App) (l []string) {
	for _, s := range a.Services {
		for j := range s.Data {
			l = append(l, fmt.Sprintf("%s-%d", s.Name, slot(s, j)))
		}
	}
	return
}

func volumeExists(v string) bool { return exec.Command("podman", "volume", "exists", v).Run() == nil }

// ---- Dışa aktarma ----

// export: uygulamayı kısa süre tümüyle durdurur, böylece veritabanı ve dosyalar aynı
// ana aittir. Kilit çağırandadır (gözcü bu sırada konteynerleri yeniden başlatmaz).
func export(app string) (err error) {
	if !nameRe.MatchString(app) {
		return errors.New("geçersiz uygulama adı")
	}
	defer clearStep(app)
	cur := filepath.Join(appsDir, app)
	a, err := load(cur)
	if err != nil {
		return err
	}
	stage := filepath.Join(stageDir, app)
	os.RemoveAll(stage)
	defer os.RemoveAll(stage)
	if err := os.MkdirAll(filepath.Join(stage, "veri"), 0700); err != nil {
		return err
	}
	up := running(a)
	warnUnsaved(a)
	startAgain := func() error {
		var errs []error
		for _, n := range up {
			errs = append(errs, podman("start", n))
		}
		up = nil
		return errors.Join(errs...)
	}
	defer func() { err = errors.Join(err, startAgain()) }()
	step(app, "durduruluyor – tutarlı kopya için kısa süre kapanacak")
	for i := len(up) - 1; i >= 0; i-- {
		if err := podman("stop", up[i]); err != nil {
			return err
		}
	}
	step(app, "veriler kopyalanıyor")
	for _, k := range dataKeys(a) {
		v := "kutu-" + a.Name + "-" + k
		if !volumeExists(v) { // eksik veriyle zip üretilmez
			return fmt.Errorf("veri birimi bulunamadı: %s. Uygulamayı bir kez başlatıp yeniden deneyin", v)
		}
		if err := podman("volume", "export", v, "--output", filepath.Join(stage, "veri", k+".tar")); err != nil {
			return fmt.Errorf("%s dışa aktarılamadı: %w", v, err)
		}
	}
	if out, err := exec.Command("cp", "-a", cur, filepath.Join(stage, "uygulama")).CombinedOutput(); err != nil {
		return fmt.Errorf("kod kopyalanamadı: %s", out)
	}
	for src, dst := range map[string]string{settingFile(app): "ayar.yaml", taskFile(app): "gorev.json"} {
		b, err := os.ReadFile(src)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stage, dst), b, 0600); err != nil {
			return err
		}
	}
	m, err := yaml.Marshal(manifest{1, app, time.Now().Format(time.RFC3339), dataKeys(a)})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, manifestName), m, 0600); err != nil {
		return err
	}
	step(app, "yeniden başlatılıyor")
	if err := startAgain(); err != nil {
		return err
	}
	step(app, "zip hazırlanıyor")
	if err := os.MkdirAll(exportDir, 0700); err != nil {
		return err
	}
	sweep(filepath.Join(exportDir, "*"), time.Hour)
	out := filepath.Join(exportDir, app+".zip")
	if err := writeZip(stage, out+".yarim"); err != nil {
		os.Remove(out + ".yarim")
		return fmt.Errorf("zip yazılamadı (disk dolu olabilir): %w", err)
	}
	if err := os.Rename(out+".yarim", out); err != nil {
		return err
	}
	key, err := randomHex()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(exportDir, app+".kod"), []byte(key), 0600); err != nil {
		return err
	}
	fmt.Println("Zip hazır:", app+".zip")
	fmt.Println("İNDİR:", key)
	return nil
}

// warnUnsaved: kutu.yaml'da 'veri' olarak yazılmamış birimler yedeğe girmez
func warnUnsaved(a App) {
	for _, u := range containers(a) {
		out, err := exec.Command("podman", "inspect", "-f", `{{range .Mounts}}{{if eq .Type "volume"}}{{.Destination}}{{"\n"}}{{end}}{{end}}`, u.Name).Output()
		if err != nil {
			continue
		}
		for _, d := range strings.Fields(string(out)) {
			if !slices.ContainsFunc(u.Svc.Data, func(x string) bool { return path.Clean(x) == path.Clean(d) }) {
				fmt.Printf("UYARI: %s içindeki %q 'veri' listesinde yok, zip'e GİRMİYOR\n", u.Svc.Name, d)
			}
		}
		if len(u.Svc.Links) > 0 {
			fmt.Println("UYARI: bağlı uygulamaların verisi bu zip'te değil, onları ayrıca indirin:", strings.Join(u.Svc.Links, ", "))
		}
	}
}

// writeZip: eklenen veri arşivini hemen siler, böylece diskte iki kopya birikmez
func writeZip(dir, out string) (err error) {
	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	defer func() { err = errors.Join(err, z.Close(), f.Close()) }()
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if d.IsDir() { // boş klasörler de korunur
			_, err := z.Create(filepath.ToSlash(rel) + "/")
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("zip'e konamayan dosya: %s", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		h.Name, h.Method = filepath.ToSlash(rel), zip.Deflate
		w, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		if _, err := io.Copy(w, in); err != nil {
			return err
		}
		if strings.HasSuffix(rel, ".tar") && strings.HasPrefix(h.Name, "veri/") {
			return os.Remove(p)
		}
		return nil
	})
}

func download(w http.ResponseWriter, r *http.Request) {
	app, key := r.URL.Query().Get("ad"), r.URL.Query().Get("anahtar")
	if !nameRe.MatchString(app) {
		http.Error(w, "geçersiz ad", 400)
		return
	}
	want, err := os.ReadFile(filepath.Join(exportDir, app+".kod"))
	if err != nil || len(want) == 0 || subtle.ConstantTimeCompare(want, []byte(key)) != 1 {
		http.Error(w, "indirme bağlantısı geçersiz ya da süresi dolmuş, zip'i yeniden hazırlayın", 403)
		return
	}
	f, err := os.Open(filepath.Join(exportDir, app+".zip"))
	if err != nil {
		http.Error(w, "zip bulunamadı, yeniden hazırlayın", 404)
		return
	}
	defer f.Close()
	record(clientIP(r), "indir", "ad="+app)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+app+`.zip"`)
	http.ServeContent(w, r, app+".zip", time.Time{}, f)
}

// ---- Zip'ten kurma ----

// isSnapshot: bildirim dosyası kökte ya da tek bir üst klasörün içinde mi
func isSnapshot(files []*zip.File) bool {
	return slices.ContainsFunc(files, func(f *zip.File) bool {
		return path.Base(f.Name) == manifestName && strings.Count(f.Name, "/") <= 1
	})
}

// trustedImage: zip'teki imaj kaydı, izin listesinde gösterilen imajdan farklı olamaz
func trustedImage(declared, recorded string) bool {
	if declared == recorded {
		return true
	}
	repo, _, _ := strings.Cut(declared, "@")
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		repo = repo[:i]
	}
	return strings.HasPrefix(recorded, repo+"@sha256:")
}

// mainService: seçilen port ve alan adının uygulanacağı servis
func mainService(a App) int {
	if i := slices.IndexFunc(a.Services, func(s Service) bool { return s.Domain != "" }); i >= 0 {
		return i
	}
	return slices.IndexFunc(a.Services, func(s Service) bool { return s.Port > 0 })
}

func wpService(a App) int {
	return slices.IndexFunc(a.Services, func(s Service) bool { return s.Env["WORDPRESS_DB_HOST"] != "" })
}

// newAddress: port ya da alan adı değişince WordPress'in adresi ne olmalı
func newAddress(old, oldDomain string, oldPort int, domain string, port int) string {
	u, err := url.Parse(old)
	if err != nil || u.Host == "" {
		return old
	}
	p := strconv.Itoa(port)
	switch {
	case domain != "" && domain != oldDomain:
		u.Host = domain
		if strings.HasSuffix(domain, ".localhost") {
			u.Scheme = "http"
		}
	case domain == "" && oldDomain != "" && u.Hostname() == oldDomain:
		u.Scheme, u.Host = "http", "localhost:"+p
	case u.Port() == strconv.Itoa(oldPort):
		u.Host = net.JoinHostPort(u.Hostname(), p)
	}
	return u.String()
}

func portFree(p int) bool {
	l, err := net.Listen("tcp", ":"+strconv.Itoa(p))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// suggestions: pencereye önceden yazılacak boş ad, port ve alan adı
func suggestions(a App) map[string]any {
	name := a.Name
	for i := 2; exists(filepath.Join(appsDir, name)) && i < 100; i++ {
		base := a.Name[:min(len(a.Name), 27)]
		name = base + "-" + strconv.Itoa(i)
	}
	m := map[string]any{"ad": name, "eskiAd": a.Name, "port": 0, "alan": "", "wp": wpService(a) >= 0}
	if i := mainService(a); i >= 0 {
		s, used := a.Services[i], usedPorts()
		p := hostPort(s)
		if p < 1024 || used[p] || !portFree(p) {
			if free, err := freePort(p, used); err == nil {
				p = free
			}
		}
		m["port"] = p
		taken := s.Domain != "" && s.Domain == netConfig().Domain
		for _, o := range installed() {
			for _, x := range o.Services {
				taken = taken || (s.Domain != "" && x.Domain == s.Domain)
			}
		}
		if !taken {
			m["alan"] = s.Domain
		}
	}
	return m
}

// readSnapshot: zip güvenilmeyen girdidir. load() kullanılmaz, çünkü sunucudaki aynı
// adlı uygulamanın panel ayarlarını (parolalarını) yedeğin üstüne uygulardı.
func readSnapshot(root string) (m manifest, a App, imgs []string, err error) {
	b, err := os.ReadFile(filepath.Join(root, manifestName))
	if err != nil {
		return
	}
	if err = yaml.Unmarshal(b, &m); err != nil || m.Version != 1 {
		err = errors.New("bu yedek biçimi tanınmıyor; Kutu'yu güncelleyin")
		return
	}
	src := filepath.Join(root, "uygulama")
	if b, err = os.ReadFile(filepath.Join(src, "kutu.yaml")); err != nil {
		return
	}
	if err = yaml.Unmarshal(b, &a); err != nil {
		return
	}
	mergeSecrets(&a, src)
	apply(&a, filepath.Join(root, "ayar.yaml"))
	for i := range a.Services {
		a.Services[i].Open = false // ağa açma yalnızca panelden
	}
	if err = validate(a); err != nil {
		return
	}
	if a.Name != m.App || !slices.Equal(dataKeys(a), m.Volumes) {
		err = errors.New("yedek tutarsız: veri listesi kutu.yaml ile uyuşmuyor")
		return
	}
	for _, k := range m.Volumes {
		if !exists(filepath.Join(root, "veri", k+".tar")) {
			err = fmt.Errorf("yedek eksik: %s verisi yok", k)
			return
		}
	}
	imgs = images(src, a)
	for i, s := range a.Services {
		if s.Image != "" && !trustedImage(s.Image, imgs[i]) {
			err = fmt.Errorf("servis '%s': imaj kaydı kutu.yaml ile uyuşmuyor", s.Name)
			return
		}
	}
	return
}

// choose: seçimleri uygular ve çakışmaları denetler; hiçbir şeyi değiştirmez
func choose(a App, c choice) (App, error) {
	next := a
	next.Services = append([]Service(nil), a.Services...)
	if c.Name != "" {
		next.Name = c.Name
	}
	if !nameRe.MatchString(next.Name) {
		return next, errors.New("uygulama adı küçük harf, rakam ve tireden oluşmalı")
	}
	for _, p := range []string{filepath.Join(appsDir, next.Name), candidate(next.Name)} {
		if exists(p) {
			return next, errors.New("bu adda bir uygulama zaten var, başka bir ad seçin")
		}
	}
	if len([]rune(c.Title)) > 100 || strings.IndexFunc(c.Title, unicode.IsControl) >= 0 {
		return next, errors.New("site başlığı en fazla 100 karakter olmalı")
	}
	first, used := mainService(next), usedPorts()
	if first >= 0 && c.Port != "" {
		p, err := strconv.Atoi(c.Port)
		if err != nil || p < 1024 || p > 65535 || used[p] || !portFree(p) {
			return next, errors.New("1024-65535 arasında boş bir port seçin")
		}
		next.Services[first].HostPort = p
		next.Services[first].Domain = strings.ToLower(strings.TrimSpace(c.Domain))
		used[p] = true
		if d := next.Services[first].Domain; d != "" && !domainRe.MatchString(d) {
			return next, errors.New("geçersiz alan adı")
		}
	}
	for i := range next.Services {
		s := &next.Services[i]
		var links []string
		for _, l := range s.Links {
			if exists(filepath.Join(appsDir, l)) {
				links = append(links, l)
			} else {
				fmt.Println("UYARI: bağlı uygulama kurulu değil, bağlantı kaldırıldı:", l)
			}
		}
		s.Links = links
		p := hostPort(*s)
		if s.Port == 0 || (i == first && c.Port != "") {
			continue
		}
		if used[p] || !portFree(p) {
			free, err := freePort(p, used)
			if err != nil {
				return next, err
			}
			s.HostPort = free
			fmt.Println(s.Name, "portu dolu olduğu için", free, "oldu")
		}
		used[hostPort(*s)] = true
	}
	if err := portClash(next); err != nil {
		return next, err
	}
	return next, nameClash(next)
}

func importSnapshot(root, file, approval, picked string) error {
	m, a, imgs, err := readSnapshot(root)
	if err != nil {
		return err
	}
	if ok, err := approved(a, file, approval); err != nil || !ok {
		if err == nil {
			info := suggestions(a)
			info["tarih"] = m.Time
			b, e := json.Marshal(info)
			if e != nil {
				return e
			}
			fmt.Println("ANLIK:", string(b))
		}
		return err
	}
	var c choice
	if picked != "" {
		if err := json.Unmarshal([]byte(picked), &c); err != nil {
			return err
		}
	}
	next, err := choose(a, c)
	if err != nil {
		return err
	}
	src := filepath.Join(root, "uygulama")
	tag := time.Now().Format("20060102-150405")
	for i, s := range next.Services {
		if s.Image == "" { // derlenen imaj yeni adla yeniden üretilir
			imgs[i] = "localhost/kutu/" + next.Name + "-" + s.Name + ":" + tag
		}
	}
	if err := ensureImages(src, a, imgs); err != nil {
		return fmt.Errorf("imaj hazırlanamadı (internet gerekir): %w", err)
	}
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	defer clearStep(next.Name)
	if next, err = choose(a, c); err != nil { // derleme sırasında durum değişmiş olabilir
		return err
	}
	if err := install(root, a, next, imgs); err != nil {
		return err
	}
	moveWordPress(a, next, c.Title)
	if err := os.Remove(filepath.Join(slotDir, next.Name+".yaml")); err != nil && !os.IsNotExist(err) {
		fmt.Println("UYARI:", err)
	}
	rememberSlots(next)
	fmt.Println("Hazır:", next.Name)
	if i := mainService(next); i >= 0 {
		s := next.Services[i]
		if s.Domain != "" {
			fmt.Println("Alan adı:", s.Domain)
		}
		fmt.Println("Port:", hostPort(s))
	}
	return nil
}

// saveLeftover: aynı adla silinmiş uygulamanın birimleri silinmeden önce diske alınır
func saveLeftover(v string) error {
	if !volumeExists(v) {
		return nil
	}
	dir := filepath.Join(oldDataDir, time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file := filepath.Join(dir, v+".tar")
	if err := podman("volume", "export", v, "--output", file); err != nil {
		return fmt.Errorf("eski veri saklanamadı, hiçbir şey silinmedi: %w", err)
	}
	fmt.Println("Bu addaki eski veri saklandı:", file)
	return podman("volume", "rm", v)
}

// install: kilit çağırandadır. Hata olursa yalnızca burada oluşturulanlar silinir.
func install(root string, old, next App, imgs []string) (err error) {
	src, name := filepath.Join(root, "uygulama"), next.Name
	cur := filepath.Join(appsDir, name)
	for _, k := range dataKeys(next) {
		if err := saveLeftover("kutu-" + name + "-" + k); err != nil {
			return err
		}
	}
	var made []string
	defer func() {
		if err == nil {
			return
		}
		if exists(filepath.Join(cur, "kutu.yaml")) {
			remove(cur)
		}
		for _, v := range made {
			podman("volume", "rm", v)
		}
		os.RemoveAll(cur)
		os.Remove(settingFile(name))
		os.Remove(taskFile(name))
	}()
	for file, v := range map[string]any{"kutu.yaml": next, ".imajlar.yaml": imgs} {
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
	// Değişkenler, port ve alan adı artık kutu.yaml'da; yalnızca kaynak ayarları kalır
	set := settings(filepath.Join(root, "ayar.yaml"))
	for k, v := range set {
		v.Env, v.EnvOnly, v.Open = nil, true, false
		set[k] = v
	}
	b, err := yaml.Marshal(set)
	if err != nil {
		return err
	}
	if err := os.WriteFile(settingFile(name), b, 0600); err != nil {
		return err
	}
	os.Remove(stopMark(name))
	step(name, "veriler yükleniyor")
	for _, k := range dataKeys(next) {
		v := "kutu-" + name + "-" + k
		if err := podman("volume", "create", v); err != nil {
			return err
		}
		made = append(made, v)
		if err := podman("volume", "import", v, filepath.Join(root, "veri", k+".tar")); err != nil {
			return fmt.Errorf("%s verisi yüklenemedi: %w", k, err)
		}
	}
	if out, err := exec.Command("cp", "-a", src, cur).CombinedOutput(); err != nil {
		return fmt.Errorf("kod kopyalanamadı: %s", out)
	}
	if b, e := os.ReadFile(filepath.Join(root, "gorev.json")); e == nil {
		var l []Task
		if err := json.Unmarshal(b, &l); err != nil {
			return fmt.Errorf("görevler okunamadı: %w", err)
		}
		for i := range l {
			for _, s := range old.Services {
				if l[i].Box == cname("kutu-", old.Name, s.Name, 0) {
					l[i].Box = cname("kutu-", name, s.Name, 0)
				}
			}
		}
		out, err := json.Marshal(l)
		if err != nil {
			return err
		}
		if err := os.WriteFile(taskFile(name), out, 0600); err != nil {
			return err
		}
	}
	step(name, "başlatılıyor")
	if err := start(cur); err != nil {
		return err
	}
	a, err := load(cur)
	if err != nil {
		return err
	}
	return verify(a, "kutu-")
}

// wpRun: tasi.php'yi web konteynerinde çalıştırır; veritabanı hazır olana kadar dener
func wpRun(s Service, box string, vars ...string) (string, error) {
	opts := []string{"-i"}
	for _, v := range vars {
		k, _, _ := strings.Cut(v, "=")
		opts = append(opts, "-e", k)
	}
	var out []byte
	var err error
	for n := 0; n < 60; n++ {
		args, env := execArgs(s, opts, box, "php")
		c := exec.Command("podman", args...)
		c.Env, c.Stdin = append(env, vars...), strings.NewReader(moveScript)
		out, err = c.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 75 {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if err != nil || !strings.Contains(string(out), "KUTU_TAMAM") {
		return "", fmt.Errorf("WordPress komutu başarısız: %s %v", strings.TrimSpace(string(out)), err)
	}
	return string(out), nil
}

// moveWordPress: adres ya da başlık değiştiyse veritabanına işler. Hata olursa kurulum
// bozulmaz (veri yerindedir), yalnızca uyarılır.
func moveWordPress(old, next App, title string) {
	w, first := wpService(next), mainService(next)
	if w < 0 || first < 0 {
		return
	}
	was, now := old.Services[first], next.Services[first]
	moved := was.Domain != now.Domain || hostPort(was) != hostPort(now)
	if !moved && title == "" {
		return
	}
	step(next.Name, "site adresi ve başlığı güncelleniyor")
	err := func() error {
		s := next.Services[w]
		box := cname("kutu-", next.Name, s.Name, 0)
		out, err := wpRun(s, box, "KUTU_ADIM=oku")
		if err != nil {
			return err
		}
		_, rest, ok := strings.Cut(out, "KUTU_URL=")
		if !ok {
			return nil // WordPress henüz kurulmamış
		}
		from, _, _ := strings.Cut(rest, "\n")
		from = strings.TrimSpace(from)
		to := from
		if moved {
			to = newAddress(from, was.Domain, hostPort(was), now.Domain, hostPort(now))
		}
		out, err = wpRun(s, box, "KUTU_ADIM=yaz", "KUTU_ESKI="+from, "KUTU_YENI="+to, "KUTU_BASLIK="+title)
		if err != nil {
			return err
		}
		fmt.Println("Site adresi:", to)
		fmt.Println(strings.TrimSpace(out))
		return syncTemplate(next.Name, s.Name, to, title)
	}()
	if err != nil {
		fmt.Println("UYARI: veriler yüklendi ama site adresi/başlığı güncellenemedi:", err)
	}
}

// syncTemplate: Kutu'nun WordPress şablonu bu değişkenleri açılışta uygular; eski
// kalırlarsa yeni adresi geri alır
func syncTemplate(app, svc, address, title string) error {
	cur := filepath.Join(appsDir, app)
	b, err := os.ReadFile(filepath.Join(cur, "kutu.yaml"))
	if err != nil {
		return err
	}
	var a App
	if err := yaml.Unmarshal(b, &a); err != nil {
		return err
	}
	changed := false
	for _, s := range a.Services {
		if s.Name != svc {
			continue
		}
		for k, v := range map[string]string{"KUTU_WP_ADRES": address, "KUTU_WP_BASLIK": title} {
			if old, ok := s.Env[k]; ok && v != "" && old != v {
				s.Env[k], changed = v, true
			}
		}
	}
	if !changed {
		return nil
	}
	if b, err = yaml.Marshal(a); err != nil {
		return err
	}
	if err := remove(cur); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(cur, "kutu.yaml"), b, 0600); err != nil {
		return errors.Join(err, start(cur))
	}
	return start(cur)
}
