package main

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"
)

const notifyFile = dataDir + "/bildirim.json"

type Notify struct {
	Webhook, Server, User, Pass, To string
}

func notifyConfig() (n Notify) {
	b, _ := os.ReadFile(notifyFile)
	json.Unmarshal(b, &n)
	return
}

// saveNotify: boş webhook ve parola eskisini korur, "-" siler
// Her kanal ayrı kaydedilir; diğerine dokunulmaz
func saveNotify(channel string, get func(string) string) error {
	old := notifyConfig()
	keep := func(v, prev string) string {
		switch v {
		case "":
			return prev
		case "-":
			return ""
		}
		return v
	}
	n := old
	if channel == "webhook" {
		n.Webhook = keep(get("webhook"), old.Webhook)
	} else {
		n.Server, n.User, n.To = get("sunucu"), get("kullanici"), get("alici")
		n.Pass = keep(get("sifre"), old.Pass)
	}
	if strings.ContainsAny(n.Server+n.User+n.To, "\r\n") {
		return errors.New("geçersiz karakter")
	}
	if u, err := url.Parse(n.Webhook); n.Webhook != "" && (err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http")) {
		return errors.New("webhook adresi http(s):// ile başlamalı")
	}
	if n.Server != "" {
		if _, port, err := net.SplitHostPort(n.Server); err != nil || n.User == "" || n.To == "" {
			return errors.New("e-posta için sunucu:port, kullanıcı ve alıcı gerekli")
		} else if port == "465" {
			return errors.New("465 desteklenmiyor, 587 (STARTTLS) kullanın")
		}
	}
	b, _ := json.Marshal(n)
	return os.WriteFile(notifyFile, b, 0600)
}

func sendMail(n Notify, subject, text string) error {
	host, _, _ := net.SplitHostPort(n.Server)
	conn, err := net.DialTimeout("tcp", n.Server, 10*time.Second)
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	// Parola şifresiz bağlantıdan asla gönderilmez
	if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
		return err
	}
	if err := c.Auth(smtp.PlainAuth("", n.User, n.Pass, host)); err != nil {
		return err
	}
	if err := c.Mail(n.User); err != nil {
		return err
	}
	if err := c.Rcpt(n.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: =?utf-8?q?Kutu?=\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n%s\r\n", n.User, n.To, subject, text)
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// send: ayarlı tüm kanallara yollar
func notifyNow(subject, text string) {
	if err := deliver(subject, text); err != nil {
		log.Print("bildirim gönderilemedi: ", err)
	}
}

func sendTo(n Notify, subject, text string) error {
	if n.Webhook == "" && n.Server == "" {
		return errors.New("bildirim ayarlanmamış")
	}
	var errs []error
	if n.Webhook != "" {
		msg := "Kutu: " + subject + "\n" + text
		// text: Slack ve benzerleri, content: Discord
		body, _ := json.Marshal(map[string]string{"text": msg, "content": msg})
		kind := "application/json"
		if strings.Contains(n.Webhook, "ntfy") {
			body, kind = []byte(msg), "text/plain; charset=utf-8"
		}
		c := http.Client{Timeout: 10 * time.Second}
		r, err := c.Post(n.Webhook, kind, strings.NewReader(string(body)))
		if err != nil {
			errs = append(errs, errors.New("webhook adresine ulaşılamadı")) // adres gizli kalsın
		} else {
			r.Body.Close()
			if r.StatusCode >= 300 {
				errs = append(errs, fmt.Errorf("webhook %d döndü", r.StatusCode))
			}
		}
	}
	if n.Server != "" {
		if err := sendMail(n, subject, text); err != nil {
			errs = append(errs, fmt.Errorf("e-posta: %w", err))
		}
	}
	return errors.Join(errs...)
}

// alert: aynı konu 6 saatte en fazla bir kez bildirilir
func alert(subject, text string) {
	h := sha256.Sum256([]byte(subject))
	mark := dataDir + "/.bildirim-" + hex.EncodeToString(h[:8])
	if st, err := os.Stat(mark); err == nil && time.Since(st.ModTime()) < 6*time.Hour {
		return
	}
	if err := deliver(subject, text); err != nil {
		log.Print("bildirim gönderilemedi: ", err)
		return
	}
	os.WriteFile(mark, nil, 0600)
}

func watchDisk() {
	for {
		if _, _, pct := diskUsage(); pct >= 80 {
			alert("Disk dolmak üzere", fmt.Sprintf("Disk %%%d dolu.", pct))
		}
		if offsiteBroken() {
			alert("Dış yedek alınamıyor", "Dış yedek diski bağlı değil ya da son aktarım başarısız.")
		}
		checkSizes()
		cleanTemp()
		time.Sleep(10 * time.Minute)
	}
}
