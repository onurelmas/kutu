package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/bcrypt"
)

var hostFile = dataDir + "/sistem-terminali" // varsa açık; yalnızca konsoldan oluşturulur

const (
	hostIdle   = 10 * time.Minute
	ticketLife = 30 * time.Second
)

type ticket struct {
	session string
	expires time.Time
}

var tickets = map[string]ticket{} // sessMu korur; her bilet tek kullanımlık

// hostAllowed: açık olmalı ve iki adımlı giriş kurulu olmalı
func hostAllowed() error {
	if !exists(hostFile) {
		return errors.New("sistem terminali kapalı: Terminal sayfasından açın")
	}
	if !exists(totpFile) {
		return errors.New("sistem terminali için önce iki adımlı girişi açın (Ayarlar)")
	}
	return nil
}

func setHostTerminal(arg string) error {
	switch arg {
	case "ac":
		if !exists(totpFile) {
			return errors.New("önce iki adımlı girişi açın (Ayarlar)")
		}
		if err := os.WriteFile(hostFile, nil, 0600); err != nil {
			return err
		}
	case "kapat":
		if err := os.Remove(hostFile); err != nil && !os.IsNotExist(err) {
			return err
		}
	default:
		return errors.New("kullanım: kutud sistem-terminali ac|kapat")
	}
	record("konsol", "sistem terminali", arg)
	fmt.Println("Sistem terminali:", map[string]string{"ac": "AÇIK", "kapat": "kapalı"}[arg])
	return nil
}

// hostTicket: parola ve yeni bir kod doğrulanırsa kısa ömürlü bilet verir
func hostTicket(w http.ResponseWriter, r *http.Request) {
	if err := hostAllowed(); err != nil {
		http.Error(w, err.Error(), 403)
		return
	}
	ip := clientIP(r)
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
	if err != nil || !checkTOTP(r.PostFormValue("kod")) {
		time.Sleep(time.Second)
		// 401 değil: oturum geçerli, yalnızca doğrulama başarısız
		http.Error(w, "hatalı parola veya kod (her kod bir kez kullanılır)", 403)
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		http.Error(w, "hata", 500)
		return
	}
	id := hex.EncodeToString(b)
	sessMu.Lock()
	delete(attempts, ip)
	for k, t := range tickets {
		if time.Now().After(t.expires) {
			delete(tickets, k)
		}
	}
	tickets[id] = ticket{token(r), time.Now().Add(ticketLife)}
	sessMu.Unlock()
	fmt.Fprint(w, id)
}

func useTicket(id, session string) bool {
	sessMu.Lock()
	defer sessMu.Unlock()
	t, ok := tickets[id]
	delete(tickets, id)
	return ok && t.session == session && time.Now().Before(t.expires)
}

func hostShell(w http.ResponseWriter, r *http.Request) {
	if hostAllowed() != nil || !useTicket(r.URL.Query().Get("bilet"), token(r)) {
		http.Error(w, "izin yok", 403)
		return
	}
	shell := "/bin/sh"
	if exists("/bin/bash") {
		shell = "/bin/bash"
	}
	c := exec.Command(shell, "-l")
	c.Dir = "/root"
	c.Env = append(os.Environ(), "TERM=xterm", "HOME=/root", "SHELL="+shell)
	bridge(w, r, c, "sistem terminali", "", hostIdle, func() bool { return hostAllowed() == nil })
}

// bridge: WebSocket ile sözde terminali bağlar. Oturum dolunca, izin kalkınca
// veya idle süresince tuşa basılmayınca (0: sınırsız) kapanır.
func bridge(w http.ResponseWriter, r *http.Request, c *exec.Cmd, label, detail string, idle time.Duration, allowed func() bool) {
	ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil) // Origin denetimi yerleşik
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(1 << 20)
	t, err := pty.StartWithSize(c, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		return
	}
	defer func() { t.Close(); c.Process.Kill(); c.Wait() }()
	session, ip := token(r), clientIP(r)
	record(ip, label+" açıldı", detail)
	defer record(ip, label+" kapandı", detail)

	var lastKey atomic.Int64
	lastKey.Store(time.Now().UnixNano())
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(2 * time.Second):
				quiet := idle > 0 && time.Since(time.Unix(0, lastKey.Load())) > idle
				if quiet || !valid(session, false) || !allowed() {
					ws.Close()
					return
				}
			}
		}
	}()
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := t.Read(b)
			if err != nil || ws.WriteMessage(websocket.BinaryMessage, b[:n]) != nil {
				ws.Close()
				return
			}
		}
	}()
	for {
		kind, msg, err := ws.ReadMessage()
		// İkili mesaj pencere boyutudur ("sütun,satır"); etkinlik sayılmaz
		if err != nil || !valid(session, kind == websocket.TextMessage) || !allowed() {
			return
		}
		if kind == websocket.BinaryMessage {
			var cols, rows uint16
			if _, e := fmt.Sscanf(string(msg), "%d,%d", &cols, &rows); e == nil && cols > 1 && rows > 1 && cols <= 500 && rows <= 200 {
				pty.Setsize(t, &pty.Winsize{Rows: rows, Cols: cols})
			}
			continue
		}
		lastKey.Store(time.Now().UnixNano())
		t.Write(msg)
	}
}
