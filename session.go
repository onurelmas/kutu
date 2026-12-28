package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	cookie    = "__Host-kutu"
	idleLimit = 30 * time.Minute // boşta kalan oturum kapanır
	maxLife   = 12 * time.Hour
	maxFails  = 5
	blockFor  = 5 * time.Minute
)

var passFile = dataDir + "/parola"

type session struct {
	created, last time.Time
	pass          [32]byte // parola veya 2FA değişirse oturum düşer
}

type attempt struct {
	n     int
	until time.Time
}

var (
	sessMu   sync.Mutex
	sessions = map[string]*session{}
	attempts = map[string]*attempt{}
	bcryptQ  = make(chan struct{}, 2) // zayıf işlemciyi korur
	setupMu  sync.Mutex
)

// secretSum: oturumun bağlı olduğu giriş bilgilerinin özeti
func secretSum(pass []byte) [32]byte {
	t, _ := os.ReadFile(totpFile)
	return sha256.Sum256(append(append([]byte{}, pass...), t...))
}

func token(r *http.Request) string {
	c, err := r.Cookie(cookie)
	if err != nil {
		return ""
	}
	return c.Value
}

// valid: oturum geçerli mi; touch ise boşta sayacı sıfırlanır
func valid(t string, touch bool) bool {
	h, err := os.ReadFile(passFile)
	sessMu.Lock()
	defer sessMu.Unlock()
	s := sessions[t]
	if s == nil {
		return false
	}
	if err != nil || s.pass != secretSum(h) || time.Since(s.last) > idleLimit || time.Since(s.created) > maxLife {
		delete(sessions, t)
		return false
	}
	if touch {
		s.last = time.Now()
	}
	return true
}

func sameOrigin(r *http.Request) bool { return r.Header.Get("Origin") == "https://"+r.Host }

// guard: oturum ister, değiştiren isteklerde kaynağı da denetler
func guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Panelin kendi kendine yaptığı durum sorgusu etkinlik sayılmaz
		if !valid(token(r), r.URL.Path != "/api/apps" && r.URL.Path != "/api/kaynak" && r.URL.Path != "/api/panel") {
			http.Error(w, "giriş gerekli", 401)
			return
		}
		if r.Method != "GET" && !sameOrigin(r) {
			http.Error(w, "kaynak reddedildi", 403)
			return
		}
		if r.Method == "GET" {
			h(w, r)
			return
		}
		sw := &statusWriter{w, 200}
		h(sw, r)
		audit(clientIP(r), r, sw.code)
	}
}

func clientIP(r *http.Request) string {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	return ip
}

// reserve: denemeyi parola bakılmadan önce sayar, böylece eşzamanlı istekler sınırı aşamaz
func reserve(ip string) bool {
	sessMu.Lock()
	defer sessMu.Unlock()
	now := time.Now()
	for k, a := range attempts {
		if now.After(a.until) {
			delete(attempts, k)
		}
	}
	a := attempts[ip]
	if a == nil {
		a = &attempt{}
		attempts[ip] = a
	}
	if a.n >= maxFails {
		return false
	}
	a.n++
	a.until = now.Add(blockFor)
	return true
}

func login(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "kaynak reddedildi", 403)
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !reserve(ip) {
		http.Error(w, "çok fazla deneme, 5 dakika bekle", 429)
		return
	}
	bcryptQ <- struct{}{}
	h, err := os.ReadFile(passFile)
	if err == nil {
		err = bcrypt.CompareHashAndPassword(h, []byte(r.PostFormValue("parola")))
	}
	<-bcryptQ
	if err != nil || !checkSecond(r.PostFormValue("kod")) {
		record(ip, "hatalı giriş", "")
		log.Printf("hatalı giriş: %s", ip)
		time.Sleep(time.Second)
		http.Error(w, "hatalı parola veya kod", 401)
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		http.Error(w, "hata", 500)
		return
	}
	t := hex.EncodeToString(b)
	sessMu.Lock()
	delete(attempts, ip)
	for k, s := range sessions { // süresi dolanları temizle
		if time.Since(s.last) > idleLimit {
			delete(sessions, k)
		}
	}
	sessions[t] = &session{time.Now(), time.Now(), secretSum(h)}
	elevate(t)
	sessMu.Unlock()
	record(ip, "giriş", "")
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: t, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func logout(w http.ResponseWriter, r *http.Request) {
	sessMu.Lock()
	delete(sessions, token(r))
	sessMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookie, Path: "/", MaxAge: -1, Secure: true, HttpOnly: true})
}

// secureHeaders: tüm panel yanıtlarına güvenlik başlıkları ekler
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// xterm satır içi stil kullandığı için style-src'de 'unsafe-inline' var
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
