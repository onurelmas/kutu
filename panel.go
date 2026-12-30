package main

import (
	"archive/zip"
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"embed"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/big"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

//go:embed web
var web embed.FS

const (
	dataDir  = "/var/lib/kutu"
	certFile = dataDir + "/panel.crt"
	keyFile  = dataDir + "/panel.key"
)

func setPassword() error {
	fmt.Print("Yeni panel parolası (en az 8 karakter): ")
	stty := func(a string) { c := exec.Command("stty", a); c.Stdin = os.Stdin; c.Run() }
	stty("-echo")
	p, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	stty("echo")
	fmt.Println()
	p = strings.TrimRight(p, "\r\n")
	if len(p) < 8 {
		return fmt.Errorf("parola çok kısa")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(passFile, h, 0600); err != nil {
		return err
	}
	record("konsol", "parola değiştirildi", "")
	return nil
}

func makeCert() error { return writeCert(certFile, keyFile, "localhost") }

var dataDirForCert = dataDir // testte değiştirilir

// keepCert: sertifika olduğu gibi kalsın mı. Yalnızca Kutu'nun ürettiği (kendinden
// imzalı, adı "kutu") sertifika bitimine 30 gün kala yenilenir.
func keepCert(file string, now time.Time) bool {
	b, err := os.ReadFile(file)
	if err != nil {
		return !os.IsNotExist(err)
	}
	p, _ := pem.Decode(b)
	if p == nil {
		return true
	}
	c, err := x509.ParseCertificate(p.Bytes)
	if err != nil || c.Subject.CommonName != "kutu" || c.Issuer.CommonName != "kutu" {
		return true
	}
	return c.NotAfter.Sub(now) > 30*24*time.Hour
}

// panelCert: her bağlantıda bakar, böylece yenileme için yeniden başlatmak gerekmez
func panelCert(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	certMu.Lock()
	defer certMu.Unlock()
	if err := makeCert(); err != nil {
		log.Print("sertifika yenilenemedi: ", err) // eskisiyle devam
	}
	c, err := tls.LoadX509KeyPair(certFile, keyFile)
	return &c, err
}

func writeCert(certFile, keyFile, name string) error {
	if keepCert(certFile, time.Now()) {
		return nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	t := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "kutu"},
		DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(2, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return err
	}
	k, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDirForCert, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: k}), 0600); err != nil {
		return err
	}
	return os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644)
}

// live: çıktıyı geldikçe yollar. İstemci kopsa da hata döndürmez,
// yoksa süren komut (yayın, geri yükleme) yarıda kesilirdi.
type live struct {
	w http.ResponseWriter
	f http.Flusher
}

func (l live) Write(p []byte) (int, error) {
	l.w.Write(p)
	if l.f != nil {
		l.f.Flush()
	}
	return len(p), nil
}

// run: komutu kutud'un kendisiyle çalıştırır, çıktıyı canlı akıtır.
// Sonuç son satırdaki \x00OK veya \x00HATA işaretidir.
func run(w http.ResponseWriter, args ...string) {
	self, _ := os.Executable()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	raw := w
	sw, _ := w.(*statusWriter)
	if sw != nil {
		raw = sw.ResponseWriter
	}
	f, _ := raw.(http.Flusher)
	out := &live{w, f}
	c := exec.Command(self, args...)
	c.Stdout, c.Stderr = out, out // aynı değer: yazımlar sırayla yapılır
	end := "\x00OK"
	if err := c.Run(); err != nil {
		end = "\x00HATA"
		if sw != nil {
			sw.code = 500 // işlem kaydı başarısız yazsın
		}
	}
	io.WriteString(out, end)
}

func apps(w http.ResponseWriter, r *http.Request) {
	type svc struct {
		Name, Service, State string
		Port, Count, Index   int
		IP, Domain           string
		Links                []string
		Env                  []string
		Open                 bool
		RAM                  string
		CPU                  float64
		DiskWarn             int
		DB                   string
		Data                 bool
		Folders              []string
	}
	type app struct {
		Services          []svc
		Pending, Previous bool
		Orphan            bool // yüklendi ama hiç yayına alınmadı
	}
	out := map[string]*app{}
	entries, _ := os.ReadDir(appsDir)
	mu.Lock()
	defer mu.Unlock()
	for _, e := range entries {
		a, err := load(appsDir + "/" + e.Name())
		if !e.IsDir() || err != nil || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		out[a.Name] = &app{Pending: exists(candidate(a.Name)), Previous: exists(previous(a.Name))}
		for _, u := range containers(a) {
			n, s := u.Name, u.Svc
			poolMu.Lock()
			ip := ips[n]
			poolMu.Unlock()
			v := svc{n, s.Name, "bekleniyor", hostPort(s), s.Count, u.Index, ip, s.Domain, s.Links, envKeys(s), s.Open, s.RAM, s.CPU, s.DiskWarn, s.Dump, len(s.Data) > 0, s.Folders}
			if st := states[n]; st != nil {
				v.State = st.text
			}
			if t := stepOf(a.Name); t != "" {
				v.State = t
			}
			out[a.Name].Services = append(out[a.Name].Services, v)
		}
	}
	for _, e := range entries {
		name, ok := strings.CutPrefix(e.Name(), ".aday-")
		if ok && e.IsDir() && nameRe.MatchString(name) && !exists(filepath.Join(appsDir, name)) {
			out[name] = &app{Pending: true, Orphan: true}
		}
	}
	_, _, pct := diskUsage()
	w.Header().Set("X-Disk", strconv.Itoa(pct))
	if h := overHeader(); h != "" {
		w.Header().Set("X-Buyuk", h)
	}
	if offsiteBroken() {
		w.Header().Set("X-Dis", "1")
	}
	json.NewEncoder(w).Encode(out)
}

var approvalRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

func upload_(w http.ResponseWriter, r *http.Request) {
	if err := os.MkdirAll(uploadDir, 0700); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	f, err := os.CreateTemp(uploadDir, "kutu-*.zip")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, http.MaxBytesReader(w, r.Body, maxSnapshot))
	f.Close()
	if err != nil {
		http.Error(w, "zip alınamadı (bağlantı koptu, disk doldu ya da zip çok büyük)", 400)
		return
	}
	if n > maxSize { // bu boyut yalnızca anlık yedeklere tanınır
		z, err := zip.OpenReader(f.Name())
		ok := err == nil && isSnapshot(z.File)
		if err == nil {
			z.Close()
		}
		if !ok {
			http.Error(w, "zip çok büyük (sınır 500 MB)", 400)
			return
		}
	}
	q := r.URL.Query()
	code := q.Get("izin")
	if !approvalRe.MatchString(code) {
		code = "" // yalnızca onay özeti kabul edilir
	}
	picked, err := json.Marshal(choice{Name: q.Get("ad"), Port: q.Get("port"), Domain: q.Get("alan"), Title: q.Get("baslik"),
		Target: q.Get("hedef"), OtherName: q.Get("farkliad"), Risk: q.Get("riskli"), Leftover: q.Get("eskiveri")})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	run(w, "yukle", f.Name(), code, string(picked))
}

func terminal(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("ad")
	mu.Lock()
	_, known := states[name]
	mu.Unlock()
	if !known {
		http.NotFound(w, r)
		return
	}
	c := exec.Command("podman", "exec", "-it", "-e", "TERM=xterm", name, "sh")
	bridge(w, r, c, "terminal", name, 0, func() bool { return true })
}

func serve() error {
	if err := makeCert(); err != nil {
		return err
	}
	static, _ := fs.Sub(web, "web")
	http.Handle("/", http.FileServerFS(static))
	http.HandleFunc("POST /giris", login)
	http.HandleFunc("GET /api/durum", status)
	http.HandleFunc("GET /installkutu", setupPage(static))
	http.HandleFunc("POST /api/kurulum", setup)
	http.HandleFunc("GET /api/kaynak", guard(resources))
	http.HandleFunc("GET /api/bildirimler", guard(recentNotices))
	http.HandleFunc("GET /api/panel", guard(dashboard))
	http.HandleFunc("GET /api/saglik", guard(healthPage))
	http.HandleFunc("POST /api/sinirla", guard(func(w http.ResponseWriter, r *http.Request) {
		run(w, "kaynak", r.FormValue("ad"), r.FormValue("servis"), r.FormValue("ram"), r.FormValue("cpu"), r.FormValue("uyari"))
		go checkSizes()
	}))
	http.HandleFunc("POST /api/klasor", guard(func(w http.ResponseWriter, r *http.Request) {
		args := []string{"klasor", r.FormValue("ad"), r.FormValue("servis"), r.FormValue("klasorler")}
		for _, k := range []string{"izin", "riskli"} {
			if r.FormValue(k) == "evet" {
				args = append(args, k)
			}
		}
		run(w, args...)
	}))
	http.HandleFunc("POST /api/kurulum-test", setupTest)
	http.HandleFunc("POST /api/bildirim-test", guard(func(w http.ResponseWriter, r *http.Request) {
		n := notifyConfig()
		if r.URL.Query().Get("kanal") == "webhook" {
			n.Server = ""
		} else {
			n.Webhook = ""
		}
		if err := sendTo(n, "Deneme bildirimi", "Bildirimler çalışıyor."); err != nil {
			http.Error(w, err.Error(), 400)
		}
	}))
	http.HandleFunc("POST /api/dogrula", guard(func(w http.ResponseWriter, r *http.Request) { run(w, "dogrula") }))
	http.HandleFunc("GET /api/onay", guard(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, freshLeft(token(r)))
	}))
	http.HandleFunc("POST /api/onay", guard(confirmIdentity))
	http.HandleFunc("POST /api/kapat", guard(func(w http.ResponseWriter, r *http.Request) { run(w, "kapat") }))
	http.HandleFunc("POST /api/ac", guard(func(w http.ResponseWriter, r *http.Request) { run(w, "ac") }))
	http.HandleFunc("POST /api/sablon", guard(installTemplate))
	http.HandleFunc("POST /api/kurtar", guard(func(w http.ResponseWriter, r *http.Request) { run(w, "kurtar") }))
	http.HandleFunc("GET /api/gorev", guard(taskList))
	http.HandleFunc("POST /api/gorev", guard(taskChange))
	http.HandleFunc("GET /api/log", guard(logStream))
	http.HandleFunc("GET /api/ayarlar", guard(panelSettings))
	http.HandleFunc("POST /api/guvenlik", guard(change))
	http.HandleFunc("POST /cikis", guard(logout))
	http.HandleFunc("GET /api/apps", guard(apps))
	http.HandleFunc("POST /api/yukle", guard(upload_))
	http.HandleFunc("POST /api/komut", guard(func(w http.ResponseWriter, r *http.Request) {
		c := r.FormValue("komut")
		if c != "baslat" && c != "durdur" && c != "log" && c != "sil" && c != "yayinla" && c != "vazgec" && c != "geri" && c != "yedekle" && c != "yeniden-kur" && c != "imaj-guncelle" {
			http.Error(w, "bilinmeyen komut", 400)
			return
		}
		run(w, c, r.FormValue("ad"))
	}))
	http.HandleFunc("GET /api/kalinti", guard(leftoverList))
	http.HandleFunc("POST /api/kalinti", guard(func(w http.ResponseWriter, r *http.Request) { run(w, "kalinti-sil", r.FormValue("ad")) }))
	http.HandleFunc("GET /api/yedekler", guard(func(w http.ResponseWriter, r *http.Request) {
		ad := r.URL.Query().Get("ad")
		if ad != "" && !nameRe.MatchString(ad) {
			http.Error(w, "geçersiz ad", 400)
			return
		}
		l, err := snapshots(ad)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		json.NewEncoder(w).Encode(l)
	}))
	http.HandleFunc("POST /api/geri-yukle", guard(func(w http.ResponseWriter, r *http.Request) {
		run(w, "geri-yukle", r.FormValue("ad"), r.FormValue("id"))
	}))
	http.HandleFunc("POST /api/kopya", guard(func(w http.ResponseWriter, r *http.Request) {
		run(w, "kopya", r.FormValue("ad"), r.FormValue("id"), r.FormValue("yeni"))
	}))
	http.HandleFunc("POST /api/ayarla", guard(func(w http.ResponseWriter, r *http.Request) {
		run(w, "ayarla", r.FormValue("ad"), r.FormValue("servis"), r.FormValue("adet"), r.FormValue("port"), r.FormValue("alan"), r.FormValue("bagli"), r.FormValue("acik"))
	}))
	http.HandleFunc("GET /terminal", guard(terminal))
	http.HandleFunc("POST /api/sistem-terminali", guard(hostTicket))
	http.HandleFunc("GET /sistem-terminali", guard(hostShell))
	http.HandleFunc("POST /api/env", guard(func(w http.ResponseWriter, r *http.Request) {
		self, _ := os.Executable()
		c := exec.Command(self, "env", r.FormValue("ad"), r.FormValue("servis"), r.FormValue("anahtar"))
		c.Stdin = strings.NewReader(r.PostFormValue("deger"))
		out, err := c.CombinedOutput()
		if err != nil {
			w.WriteHeader(500)
		}
		w.Write(out)
	}))
	http.HandleFunc("POST /api/parola", guard(func(w http.ResponseWriter, r *http.Request) {
		self, _ := os.Executable()
		c := exec.Command(self, "db-parola", r.PostFormValue("ad"), r.PostFormValue("servis"))
		c.Stdin = strings.NewReader(r.PostFormValue("yeni"))
		out, err := c.CombinedOutput()
		if err != nil {
			w.WriteHeader(500)
		}
		w.Write(out)
	}))
	http.HandleFunc("POST /api/disa-aktar", guard(func(w http.ResponseWriter, r *http.Request) { run(w, "disa-aktar", r.FormValue("ad")) }))
	http.HandleFunc("GET /api/indir", guard(download))
	http.HandleFunc("GET /api/islemler", guard(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(recent(200))
	}))
	scrubLog() // eski sürümlerin kayda yazdığı parolaları temizler
	panelHandler = secureHeaders(netGate(require2FA(requireFresh(http.DefaultServeMux))))
	addr := os.Getenv("KUTU_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8443"
		if netConfig().Open {
			addr = ":8443"
		}
	}
	srv := &http.Server{Addr: addr, Handler: panelHandler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		TLSConfig: &tls.Config{GetCertificate: panelCert}}
	return srv.ListenAndServeTLS("", "")
}
