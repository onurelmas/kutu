package main

import (
	"net/http"
	"sync"
	"time"
)

// Üç düzey: serbest; süreli (son 5 dakikada doğrulama kodu); tek kullanımlık
// (her işlem için yeni kod). Risk açıklaması ve "emin misin" panelde sorulur.
const (
	freshFor  = 5 * time.Minute
	permitFor = time.Minute

	levelFree  = 0
	levelFresh = 1
	levelOnce  = 2
)

var (
	freshMu sync.Mutex
	fresh   = map[string]time.Time{} // oturum -> süreli onayın bitişi
	permits = map[string]time.Time{} // oturum -> tek kullanımlık onayın bitişi
)

func elevate(session string) {
	freshMu.Lock()
	defer freshMu.Unlock()
	for k, until := range fresh {
		if time.Now().After(until) {
			delete(fresh, k)
		}
	}
	fresh[session] = time.Now().Add(freshFor)
}

func permit(session string) {
	freshMu.Lock()
	defer freshMu.Unlock()
	permits[session] = time.Now().Add(permitFor)
}

func usePermit(session string) bool {
	freshMu.Lock()
	defer freshMu.Unlock()
	ok := time.Now().Before(permits[session])
	delete(permits, session)
	return ok
}

func freshLeft(session string) int {
	freshMu.Lock()
	defer freshMu.Unlock()
	return max(0, int(time.Until(fresh[session]).Seconds()))
}

func level(r *http.Request) int {
	switch r.URL.Path {
	case "/api/klasor":
		return levelOnce // sunucudaki dosyalar uygulamaya açılır
	case "/api/kalinti":
		if r.Method == "GET" {
			return levelFree
		}
		return levelOnce // veri kalıcı olarak silinir
	case "/api/geri-yukle", "/api/kurtar", "/api/parola", "/api/kapat", "/api/disa-aktar", "/terminal":
		return levelOnce
	case "/api/kopya", "/api/sablon", "/api/ayarla", "/api/env", "/api/sinirla":
		return levelFresh
	case "/api/yukle":
		if r.URL.Query().Get("izin") != "" { // derleyip çalıştıran adım
			return levelOnce
		}
		return levelFresh
	case "/api/gorev":
		if r.Method == "GET" {
			return levelFree
		}
		if op := r.FormValue("islem"); op == "sil" {
			return levelFresh
		}
		return levelOnce // ekle ve çalıştır: sunucuda komut çalıştırır
	case "/api/komut":
		switch r.FormValue("komut") {
		case "sil", "geri", "yayinla", "yeniden-kur", "imaj-guncelle", "durdur":
			return levelOnce
		case "vazgec":
			return levelFresh
		}
	}
	return levelFree
}

func requireFresh(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l := level(r)
		if (l == levelFresh && freshLeft(token(r)) == 0) || (l == levelOnce && !usePermit(token(r))) {
			http.Error(w, "bu işlem için doğrulama kodu gerekli", 403)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// confirm: iki adımlı giriş kodu (ya da kurtarma kodu) doğruysa izin verir
func confirmIdentity(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !reserve(ip) {
		http.Error(w, "çok fazla deneme, 5 dakika bekle", 429)
		return
	}
	if !checkSecond(r.PostFormValue("kod")) {
		http.Error(w, "kod hatalı (her kod bir kez kullanılır, yenisini bekle)", 403)
		return
	}
	sessMu.Lock()
	delete(attempts, ip)
	sessMu.Unlock()
	elevate(token(r))
	if r.PostFormValue("tek") == "1" {
		permit(token(r))
	}
}
