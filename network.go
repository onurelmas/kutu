package main

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
)

// Ağ ayarı. Bu bilgisayardan (localhost) erişim her zaman açıktır; kilitlenme olmaz.
type NetConfig struct {
	Open     bool     // ağdan erişim
	Allow    []string // izinli IP veya alt ağlar
	Domain   string   // panelin 443 portundaki alan adı
	Terminal bool     // sistem terminali ağdan kullanılabilsin mi
}

var (
	netFile      = dataDir + "/ag.json"
	panelHandler http.Handler
)

func netConfig() (c NetConfig) {
	b, _ := os.ReadFile(netFile)
	json.Unmarshal(b, &c)
	return
}

func prefixes(list []string) (l []netip.Prefix, err error) {
	for _, s := range list {
		p, e := netip.ParsePrefix(s)
		if e != nil {
			a, e2 := netip.ParseAddr(s)
			if e2 != nil {
				return nil, fmt.Errorf("geçersiz adres: %s", s)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		if p.Bits() < 8 {
			return nil, fmt.Errorf("çok geniş aralık: %s (en az /8)", s)
		}
		l = append(l, p.Masked())
	}
	return l, nil
}

func netAllowed(c NetConfig, ip, path string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap().WithZone("")
	if a.IsLoopback() {
		return true
	}
	if !c.Open || (!c.Terminal && strings.HasSuffix(path, "/sistem-terminali")) {
		return false
	}
	l, err := prefixes(c.Allow)
	if err != nil {
		return false
	}
	for _, p := range l {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// netGate: her istekte güncel listeye bakar, liste değişikliği hemen geçerli olur
func netGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !netAllowed(netConfig(), clientIP(r), r.URL.Path) {
			http.Error(w, "bu adresten erişime izin yok", 403)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// saveNet: kaydeder; yeniden başlatma gerekiyorsa true döner
func saveNet(from string, get func(string) string) (bool, error) {
	c := NetConfig{Open: get("acik") != "", Terminal: get("terminal") != "",
		Domain: strings.ToLower(strings.TrimSpace(get("alan"))),
		Allow:  strings.FieldsFunc(get("izinli"), func(r rune) bool { return r == ',' || r == ' ' })}
	if _, err := prefixes(c.Allow); err != nil {
		return false, err
	}
	if c.Open && len(c.Allow) == 0 {
		return false, errors.New("ağa açmak için en az bir izinli adres yazın, örneğin 192.168.1.0/24")
	}
	if c.Domain != "" {
		if !c.Open || !domainRe.MatchString(c.Domain) {
			return false, errors.New("alan adı için ağ erişimi açık ve ad geçerli olmalı")
		}
		for _, a := range installed() {
			for _, s := range a.Services {
				if s.Domain == c.Domain || hostPort(s) == 443 || hostPort(s) == 80 {
					return false, fmt.Errorf("%s uygulaması bu alan adını ya da 80/443 portunu kullanıyor", a.Name)
				}
			}
		}
	}
	if ip := net.ParseIP(from); (ip == nil || !ip.IsLoopback()) && !netAllowed(c, from, "/") {
		return false, errors.New("bu ayar seni dışarıda bırakır (adresin: " + from + ")")
	}
	old := netConfig()
	b, _ := json.Marshal(c)
	return old.Open != c.Open || old.Domain != c.Domain, os.WriteFile(netFile, b, 0600)
}

// fingerprint: kendinden imzalı sertifikayı ilk bağlantıda doğrulamak için
func fingerprint() string {
	b, _ := os.ReadFile(certFile)
	p, _ := pem.Decode(b)
	if p == nil {
		return ""
	}
	h := sha256.Sum256(p.Bytes)
	return strings.ReplaceAll(fmt.Sprintf("% X", h[:]), " ", ":")
}
