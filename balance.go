package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Panel ayarları kutu.yaml'ın önüne geçer ve güncellemelerde korunur
type Setting struct {
	Count    int               `yaml:"adet"`
	HostPort int               `yaml:"disport"`
	Domain   string            `yaml:"alan"`
	Links    []string          `yaml:"bagli"`
	Open     bool              `yaml:"acik,omitempty"`
	RAM      string            `yaml:"ram,omitempty"`
	CPU      float64           `yaml:"cpu,omitempty"`
	DiskWarn int               `yaml:"uyari_mb,omitempty"`
	Env      map[string]string `yaml:"env,omitempty"` // kutu.yaml\'dakinden öncelikli
	EnvOnly  bool              `yaml:"yalniz_env,omitempty"`
	Folders  []string          `yaml:"klasorler,omitempty"`
}

var domainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

func settingFile(app string) string { return filepath.Join(appsDir, "."+app+".ayar.yaml") }

func settings(file string) map[string]Setting {
	m := map[string]Setting{}
	b, _ := os.ReadFile(file)
	if err := yaml.Unmarshal(b, &m); err != nil {
		log.Print(err)
	}
	return m
}

func apply(a *App, file string) {
	m := settings(file)
	for i := range a.Services {
		if v, ok := m[a.Services[i].Name]; ok {
			s := &a.Services[i]
			s.Open, s.DiskWarn, s.Folders = v.Open, v.DiskWarn, v.Folders
			if v.RAM != "" {
				s.RAM = v.RAM
			}
			if v.CPU > 0 {
				s.CPU = v.CPU
			}
			if !v.EnvOnly {
				s.Count, s.HostPort, s.Domain, s.Links = v.Count, v.HostPort, v.Domain, v.Links
			}
			env := map[string]string{}
			for k, val := range s.Env {
				env[k] = val
			}
			for k, val := range v.Env {
				env[k] = val
			}
			s.Env = env
		}
	}
}

func cname(prefix, app, svc string, i int) string {
	n := prefix + app + "-" + svc
	if i > 0 {
		n += "." + strconv.Itoa(i+1) // servis adında nokta olamaz, çakışmaz
	}
	return n
}

type unit struct {
	Name  string
	Svc   Service
	Index int
}

// containers: uygulamanın tüm konteynerleri, başlama sırasıyla
func containers(a App) []unit {
	var l []unit
	for _, s := range a.Services {
		for i := 0; i < max(s.Count, 1); i++ {
			l = append(l, unit{cname("kutu-", a.Name, s.Name, i), s, i})
		}
	}
	return l
}

func containerIP(name string) string {
	out, _ := exec.Command("podman", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", name).Output()
	if f := strings.Fields(string(out)); len(f) > 0 {
		return f[0]
	}
	return ""
}

func installed() []App {
	var l []App
	entries, _ := os.ReadDir(appsDir)
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if a, err := load(filepath.Join(appsDir, e.Name())); err == nil {
			l = append(l, a)
		}
	}
	return l
}

// portClash: aynı dış portu isteyen iki servis olamaz
func portClash(a App) error {
	used := map[int]string{8443: "panel"}
	domains := map[string]string{}
	if d := netConfig().Domain; d != "" {
		domains[d] = "panel"
	}
	for _, o := range installed() {
		if o.Name == a.Name {
			continue
		}
		for _, s := range o.Services {
			used[hostPort(s)] = o.Name + "/" + s.Name
			if s.Domain != "" {
				domains[s.Domain] = o.Name + "/" + s.Name
			}
		}
	}
	for _, s := range a.Services {
		if s.Domain == "" {
			continue
		}
		if who, ok := domains[s.Domain]; ok {
			return fmt.Errorf("%s alan adı dolu (%s)", s.Domain, who)
		}
		domains[s.Domain] = a.Name + "/" + s.Name
	}
	if len(domains) > 0 { // yönlendirici varken 80 onundur
		if who, ok := used[80]; ok {
			return fmt.Errorf("80 portu alan adı yönlendirmesine ayrılmalı (%s kullanıyor)", who)
		}
		used[80] = "alan adı yönlendirici"
		if who, ok := used[443]; ok {
			return fmt.Errorf("443 portu alan adı yönlendirmesine ayrılmalı (%s kullanıyor)", who)
		}
		used[443] = "alan adı yönlendirici"
	}
	for _, s := range a.Services {
		p := hostPort(s)
		if p == 0 {
			continue
		}
		if who, ok := used[p]; ok {
			return fmt.Errorf("%d portu dolu (%s)", p, who)
		}
		used[p] = a.Name + "/" + s.Name
	}
	return nil
}

// configure: kopya sayısı ve dış portu değiştirip uygulamayı yeniden kurar. Kilit çağırandadır.
func configure(app, svc, count, port, domain, linked, open string) error {
	links := strings.FieldsFunc(linked, func(r rune) bool { return r == ',' || r == ' ' })
	for _, l := range links {
		if !nameRe.MatchString(l) || l == app || !exists(filepath.Join(appsDir, l)) {
			return fmt.Errorf("bağlanılacak uygulama yok: %s", l)
		}
	}
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain != "" && !domainRe.MatchString(domain) {
		return errors.New("geçersiz alan adı")
	}
	if !nameRe.MatchString(app) {
		return errors.New("geçersiz uygulama adı")
	}
	n, e1 := strconv.Atoi(count)
	p, e2 := strconv.Atoi(port)
	if e1 != nil || e2 != nil || n < 0 || n > 8 || p < 0 || p > 65535 {
		return errors.New("kopya sayısı 1-8, port 1-65535 olmalı")
	}
	cur := filepath.Join(appsDir, app)
	a, err := load(cur)
	if err != nil {
		return err
	}
	next := a
	next.Services = append([]Service(nil), a.Services...)
	var s *Service
	for i := range next.Services {
		if next.Services[i].Name == svc {
			s = &next.Services[i]
		}
	}
	if s == nil || (s.Port > 0 && p == 0) {
		return errors.New("böyle bir servis yok ya da port eksik")
	}
	if n > 1 && len(s.Data) > 0 {
		return errors.New("veri klasörü olan servis çoğaltılamaz (veri bozulabilir)")
	}
	if s.Count > 0 {
		n = max(n, 1) // dengeleyiciye geçen servis orada kalır
	}
	changed := p > 0 && p != hostPort(*s)
	oldDomain, oldPort := s.Domain, hostPort(*s)
	s.Count, s.HostPort, s.Domain, s.Links, s.Open = n, p, domain, links, open != ""
	if err := portClash(next); err != nil {
		return err
	}
	if changed {
		l, err := net.Listen("tcp", ":"+port)
		if err != nil {
			return fmt.Errorf("%d portu sunucuda kullanımda", p)
		}
		l.Close()
	}
	old, oldErr := os.ReadFile(settingFile(app))
	m := settings(settingFile(app))
	v := m[svc] // kaynak ayarları ve değişkenler korunur
	v.Count, v.HostPort, v.Domain, v.Links, v.Open, v.EnvOnly = n, p, domain, links, open != "", false
	if address := movedWPAddress(s.Env["KUTU_WP_ADRES"], oldDomain, oldPort, domain, hostPort(*s)); s.Env["KUTU_WP_ADRES"] != "" && address != "" {
		if v.Env == nil {
			v.Env = map[string]string{}
		}
		v.Env["KUTU_WP_ADRES"] = address
	}
	m[svc] = v
	b, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	if err := remove(cur); err != nil {
		return err
	}
	if err = os.WriteFile(settingFile(app), b, 0600); err == nil {
		err = start(cur)
	}
	if err != nil { // eski ayara dön
		remove(cur)
		if oldErr == nil {
			os.WriteFile(settingFile(app), old, 0600)
		} else {
			os.Remove(settingFile(app))
		}
		err = errors.Join(err, start(cur))
	}
	if exists(stopMark(app)) {
		for _, u := range containers(next) {
			podman("stop", "--ignore", u.Name)
		}
	}
	return err
}

type pool struct {
	listener net.Listener
	addr     string
	targets  []string
	next     int
}

var (
	poolMu sync.Mutex
	pools  = map[int]*pool{}
	ips    = map[string]string{}   // konteyner -> IP, poolMu korur
	routes = map[string][]string{} // alan adı -> hedefler
	turn   int
	webUp  bool // 80 dinleniyor mu
)

// balance: "adet" tanımlı servislerin dış portunu kutud dinler, kopyalara sırayla dağıtır
func balance() {
	for {
		apps := installed()
		args := []string{"inspect", "-f", "{{.Name}} {{.State.Running}} {{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}"}
		for _, a := range apps {
			for _, u := range containers(a) {
				args = append(args, u.Name)
			}
		}
		found := map[string]string{}
		if len(args) > 3 {
			out, _ := exec.Command("podman", args...).Output() // olmayan konteyner varsa diğerleri yine yazılır
			for _, line := range strings.Split(string(out), "\n") {
				if f := strings.Fields(line); len(f) >= 3 && f[1] == "true" {
					found[f[0]] = f[2]
				}
			}
		}
		want := map[int][]string{}
		domains := map[string][]string{}
		open := map[int]bool{}
		for _, a := range apps {
			for _, u := range containers(a) {
				if u.Svc.Port == 0 {
					continue
				}
				p, d := hostPort(u.Svc), u.Svc.Domain
				if _, ok := want[p]; !ok && u.Svc.Count > 0 {
					want[p] = nil
					open[p] = u.Svc.Open
				}
				if _, ok := domains[d]; !ok && d != "" {
					domains[d] = nil
				}
				mu.Lock()
				st := states[u.Name]
				sick := st != nil && st.fails > 0
				mu.Unlock()
				if ip := found[u.Name]; ip != "" && !sick {
					target := net.JoinHostPort(ip, strconv.Itoa(u.Svc.Port))
					if u.Svc.Count > 0 {
						want[p] = append(want[p], target)
					}
					if d != "" {
						domains[d] = append(domains[d], target)
					}
				}
			}
		}
		if c := netConfig(); c.Open && c.Domain != "" {
			domains[c.Domain] = nil // sertifika ve 443 dinleyicisi panel için de kurulsun
		}
		poolMu.Lock()
		ips, routes = found, domains
		if len(routes) > 0 && !webUp {
			webUp = serveDomains()
		}
		for p, pl := range pools {
			if _, ok := want[p]; !ok {
				pl.listener.Close()
				delete(pools, p)
			}
		}
		for p, targets := range want {
			addr := net.JoinHostPort(bindAddr(Service{Open: open[p]}), strconv.Itoa(p))
			if pools[p] != nil && pools[p].addr != addr {
				pools[p].listener.Close()
				delete(pools, p)
			}
			if pools[p] == nil {
				l, err := net.Listen("tcp", addr)
				if err != nil {
					log.Print(err) // sonraki turda yeniden denenir
					continue
				}
				pools[p] = &pool{listener: l, addr: addr}
				go accept(pools[p])
			}
			pools[p].targets = targets
		}
		poolMu.Unlock()
		time.Sleep(2 * time.Second)
	}
}

// serveDomains: gelen isteği alan adına göre ilgili servise iletir (HTTP)
func serveDomains() bool {
	addr := os.Getenv("KUTU_WEB")
	if addr == "" {
		addr = ":80"
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		log.Print(err)
		return false
	}
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.Out.URL.Scheme, r.Out.URL.Host = "http", r.In.Context().Value(targetKey{}).(string)
		r.Out.Host = r.In.Host
		r.SetXForwarded() // uygulama ziyaretçinin IP'sini buradan görür
	}}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		// Panel yalnızca şifreli bağlantıda sunulur; izin denetimi panelin kendi zincirindedir
		if c := netConfig(); c.Open && c.Domain != "" && strings.EqualFold(host, c.Domain) && panelHandler != nil {
			if r.TLS == nil {
				http.Redirect(w, r, "https://"+c.Domain+r.URL.RequestURI(), http.StatusMovedPermanently)
				return
			}
			panelHandler.ServeHTTP(w, r)
			return
		}
		poolMu.Lock()
		targets, known := routes[strings.ToLower(host)]
		turn++
		n := turn
		poolMu.Unlock()
		if !known {
			http.NotFound(w, r)
			return
		}
		if len(targets) == 0 {
			http.Error(w, "uygulama şu an çalışmıyor", 503)
			return
		}
		// Gerçek sertifika varken (Let's Encrypt açık) uygulamalar da HTTPS'e yönlendirilir
		if r.TLS == nil && exists(acmeFile) {
			http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusPermanentRedirect)
			return
		}
		proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetKey{}, targets[n%len(targets)])))
	})
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: manager.HTTPHandler(handler)}
	if b, err := os.ReadFile(acmeFile); err == nil {
		manager.Email = strings.TrimSpace(string(b))
	}
	go func() { log.Print(srv.Serve(l)) }()
	secure := os.Getenv("KUTU_TLS")
	if secure == "" {
		secure = ":443"
	}
	tlsSrv := &http.Server{Addr: secure, ReadHeaderTimeout: 10 * time.Second, Handler: handler,
		TLSConfig: &tls.Config{GetCertificate: pickCert, NextProtos: []string{"h2", "http/1.1", "acme-tls/1"}}}
	go func() { log.Print(tlsSrv.ListenAndServeTLS("", "")) }()
	return true
}

var certMu sync.Mutex

// domainCert: sertifika/<alan>.crt ve .key kullanılır; yoksa kendinden imzalı üretilir
func domainCert(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	name := strings.ToLower(h.ServerName)
	poolMu.Lock()
	_, known := routes[name] // yalnızca tanımlı alan adları (dosya yolu güvenli)
	poolMu.Unlock()
	if !known {
		return nil, errors.New("bilinmeyen alan adı")
	}
	certMu.Lock()
	defer certMu.Unlock()
	base := filepath.Join(dataDir, "sertifika", name)
	if err := os.MkdirAll(filepath.Dir(base), 0700); err != nil {
		return nil, err
	}
	// Yoksa üretir, Kutu'nun süresi dolan sertifikasını yeniler
	if err := writeCert(base+".crt", base+".key", name); err != nil {
		return nil, err
	}
	c, err := tls.LoadX509KeyPair(base+".crt", base+".key")
	return &c, err
}

type targetKey struct{}

func accept(p *pool) {
	for {
		c, err := p.listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		go forward(p, c)
	}
}

func forward(p *pool, c net.Conn) {
	defer c.Close()
	poolMu.Lock()
	targets, first := p.targets, p.next
	p.next++
	poolMu.Unlock()
	for i := range targets { // bağlanamazsa sıradaki kopya
		b, err := net.DialTimeout("tcp", targets[(first+i)%len(targets)], 3*time.Second)
		if err != nil {
			continue
		}
		defer b.Close()
		go func() {
			io.Copy(b, c)
			b.(*net.TCPConn).CloseWrite()
		}()
		io.Copy(c, b)
		return
	}
}
