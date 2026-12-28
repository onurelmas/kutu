package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

var logFile = dataDir + "/islem.log"

var logMu sync.Mutex

type Event struct {
	Time   time.Time `json:"zaman"`
	Who    string    `json:"kim"` // IP adresi veya "konsol"
	Action string    `json:"islem"`
	Detail string    `json:"ayrinti"`
}

func record(who, action, detail string) {
	logMu.Lock()
	defer logMu.Unlock()
	if i, err := os.Stat(logFile); err == nil && i.Size() > 2<<20 {
		os.Rename(logFile, logFile+".1")
	}
	f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		log.Print(err)
		return
	}
	defer f.Close()
	json.NewEncoder(f).Encode(Event{time.Now(), who, action, detail})
}

// recent: en yeni kayıt başta
func recent(n int) []Event {
	logMu.Lock()
	defer logMu.Unlock()
	var all []Event
	for _, p := range []string{logFile + ".1", logFile} {
		b, _ := os.ReadFile(p)
		for _, line := range bytes.Split(b, []byte("\n")) {
			var e Event
			if json.Unmarshal(line, &e) == nil {
				all = append(all, e)
			}
		}
	}
	slices.Reverse(all)
	return all[:min(n, len(all))]
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(c int) {
	s.code = c
	s.ResponseWriter.WriteHeader(c)
}

// audit: değiştiren bir isteği sonucuyla kaydeder (yalnızca bilinen, gizli olmayan alanlar)
func audit(who string, r *http.Request, code int) {
	if r.PostForm.Get("komut") == "log" {
		return
	}
	d := strings.Fields(auditDetail(r.URL.Path, r.PostForm.Get))
	if code >= 400 {
		d = append(d, "BAŞARISIZ")
	}
	record(who, strings.TrimPrefix(r.URL.Path, "/api/"), strings.Join(d, " "))
}

// auditDetail: "yeni" ve "anahtar" bazı işlemlerde parola ya da gizli anahtardır;
// yalnızca gizli olmadıkları bilinen yerlerde yazılır
func auditDetail(path string, get func(string) string) string {
	var d []string
	for _, k := range []string{"islem", "komut", "ad", "id", "servis", "adet", "port", "alan", "bagli", "yeni", "anahtar"} {
		v := get(k)
		if k == "yeni" && path != "/api/kopya" &&
			!(path == "/api/guvenlik" && slices.Contains([]string{"plan", "sinir", "dis-hedef", "letsencrypt", "ice-aktar"}, get("islem"))) {
			continue
		}
		if k == "anahtar" && path != "/api/env" {
			continue
		}
		if v != "" {
			d = append(d, k+"="+v)
		}
	}
	return strings.Join(d, " ")
}

// scrubDetail: eski kayıtlardaki gizli değerleri siler
func scrubDetail(action, detail string) string {
	secret := ""
	switch {
	case action == "parola", action == "guvenlik" && (strings.Contains(detail, "islem=parola") || strings.Contains(detail, "islem=2fa-ac")):
		secret = "yeni="
	case action == "guvenlik" && strings.Contains(detail, "islem=ice-aktar"):
		secret = "anahtar="
	default:
		return detail
	}
	before, _, found := strings.Cut(detail, secret)
	if !found {
		return detail
	}
	out := before + secret + "(silindi)"
	if strings.HasSuffix(detail, "BAŞARISIZ") {
		out += " BAŞARISIZ"
	}
	return out
}

func scrubLog() {
	logMu.Lock()
	defer logMu.Unlock()
	for _, p := range []string{logFile, logFile + ".1"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var out bytes.Buffer
		changed := false
		for _, line := range bytes.Split(b, []byte("\n")) {
			var e Event
			if json.Unmarshal(line, &e) != nil {
				continue
			}
			if clean := scrubDetail(e.Action, e.Detail); clean != e.Detail {
				e.Detail, changed = clean, true
			}
			json.NewEncoder(&out).Encode(e)
		}
		if changed {
			if err := os.WriteFile(p, out.Bytes(), 0600); err != nil {
				log.Print("işlem kaydı temizlenemedi: ", err)
			}
		}
	}
}
