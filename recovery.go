package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
)

var (
	recoveryFile = dataDir + "/kurtarma" // kodların yalnızca özeti saklanır
	recoveryMu   sync.Mutex
)

func codeHash(code string) string {
	c := strings.NewReplacer(" ", "", "-", "").Replace(strings.ToLower(code))
	h := sha256.Sum256([]byte(c))
	return hex.EncodeToString(h[:])
}

// newRecovery: 8 yeni tek kullanımlık kod üretir, eskiler geçersiz olur
func newRecovery() ([]string, error) {
	const abc = "abcdefghijklmnopqrstuvwxyz234567"
	var codes, hashes []string
	for range 8 {
		b := make([]byte, 10)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		for i := range b {
			b[i] = abc[b[i]%32]
		}
		c := string(b[:5]) + "-" + string(b[5:])
		codes, hashes = append(codes, c), append(hashes, codeHash(c))
	}
	recoveryMu.Lock()
	defer recoveryMu.Unlock()
	j, _ := json.Marshal(hashes)
	return codes, os.WriteFile(recoveryFile, j, 0600)
}

func recoveryList() (l []string) {
	b, _ := os.ReadFile(recoveryFile)
	json.Unmarshal(b, &l)
	return
}

func useRecovery(code string) bool {
	recoveryMu.Lock()
	defer recoveryMu.Unlock()
	l := recoveryList()
	i := slices.Index(l, codeHash(code))
	if i < 0 {
		return false
	}
	j, _ := json.Marshal(slices.Delete(l, i, i+1))
	if os.WriteFile(recoveryFile, j, 0600) != nil {
		return false // silinemeyen kod kabul edilmez
	}
	record("panel", "kurtarma kodu kullanıldı", "")
	return true
}

// checkSecond: ikinci adım; telefondaki kod ya da bir kurtarma kodu
func checkSecond(code string) bool { return checkTOTP(code) || useRecovery(code) }

// require2FA: iki adımlı giriş kurulmadan yalnızca onu kurmaya yarayan istekler geçer
func require2FA(next http.Handler) http.Handler {
	allowed := []string{"/api/durum", "/api/kurulum", "/api/kurulum-test", "/api/apps", "/api/ayarlar", "/api/guvenlik", "/api/onay"}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		guarded := strings.HasPrefix(p, "/api/") || p == "/terminal" || p == "/sistem-terminali"
		if guarded && !slices.Contains(allowed, p) && !exists(totpFile) {
			http.Error(w, "önce iki adımlı girişi kurun", 403)
			return
		}
		next.ServeHTTP(w, r)
	})
}
