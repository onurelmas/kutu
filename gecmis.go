package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Son bildirimler: her satır bir JSON kaydı. Kanal tanımlı olmasa da yazılır.
const noticeFile = dataDir + "/bildirimler.jsonl"
const noticeKeep = 100

type notice struct {
	Time    time.Time `json:"zaman"`
	Subject string    `json:"konu"`
	Text    string    `json:"metin"`
	Status  string    `json:"durum"`
}

var noticeMu sync.Mutex

func appendNotice(file string, n notice) error {
	noticeMu.Lock()
	defer noticeMu.Unlock()
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if e := f.Close(); err == nil {
		err = e
	}
	if st, e := os.Stat(file); err == nil && e == nil && st.Size() > 128<<10 {
		data, e := os.ReadFile(file)
		if e != nil {
			return e
		}
		lines := strings.SplitAfter(string(data), "\n")
		lines = lines[max(0, len(lines)-noticeKeep-1):]
		err = os.WriteFile(file, []byte(strings.Join(lines, "")), 0600)
	}
	return err
}

// readNotices: en yeni önce, en fazla noticeKeep kayıt
func readNotices(file string) []notice {
	out := []notice{}
	b, _ := os.ReadFile(file)
	lines := strings.Split(string(b), "\n")
	slices.Reverse(lines)
	for _, line := range lines {
		var n notice
		if len(out) < noticeKeep && json.Unmarshal([]byte(line), &n) == nil {
			out = append(out, n)
		}
	}
	return out
}

// deliver: tanımlı kanallara gönderir ve sonucu geçmişe yazar
func deliver(subject, text string) error {
	c := notifyConfig()
	status, err := "kanal tanımlı değil", error(nil)
	if c.Webhook != "" || c.Server != "" {
		status = "gönderildi"
		if err = sendTo(c, subject, text); err != nil {
			status = "gönderilemedi"
		}
	}
	if e := appendNotice(noticeFile, notice{time.Now(), subject, text, status}); e != nil {
		log.Print("bildirim geçmişi yazılamadı: ", e)
	}
	return err
}

func recentNotices(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(readNotices(noticeFile))
}
