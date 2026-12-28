package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Görevler yalnızca konteyner içinde çalışır (podman exec).
type Task struct {
	ID, Box, Cmd, When string
	Last               time.Time
	Status, Output     string
}

var (
	taskMu      sync.Mutex
	taskRunning = map[string]bool{}
)

func taskFile(app string) string { return filepath.Join(appsDir, "."+app+".gorev.json") }

func readTasks(app string) (l []Task) {
	b, _ := os.ReadFile(taskFile(app))
	json.Unmarshal(b, &l)
	return
}

func writeTasks(app string, l []Task) error {
	b, _ := json.Marshal(l)
	return os.WriteFile(taskFile(app), b, 0600)
}

// schedule: "15" (dakikada bir, en az 5) ya da "03:00" (her gün)
func validWhen(w string) bool {
	if n, err := strconv.Atoi(w); err == nil {
		return n >= 5 && n <= 10080
	}
	_, err := time.Parse("15:04", w)
	return err == nil
}

func taskDue(t Task, now time.Time) bool {
	if n, err := strconv.Atoi(t.When); err == nil {
		return now.Sub(t.Last) >= time.Duration(n)*time.Minute
	}
	at, err := time.Parse("15:04", t.When)
	due := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
	return err == nil && !now.Before(due) && t.Last.Before(due)
}

// tail: çıktının yalnızca sonu saklanır
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 16<<10 {
		t.b = t.b[len(t.b)-16<<10:]
	}
	return len(p), nil
}

func runTask(app string, t Task) {
	key := app + "/" + t.ID
	taskMu.Lock()
	busy := taskRunning[key]
	taskRunning[key] = true
	taskMu.Unlock()
	if busy {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	out := &tail{}
	// timeout: süre dolunca komut konteynerin içinde de sonlansın
	var svc Service
	if a, err := load(filepath.Join(appsDir, app)); err == nil {
		for _, u := range containers(a) {
			if u.Name == t.Box {
				svc = u.Svc
			}
		}
	}
	args, env := execArgs(svc, nil, t.Box, "timeout", "600", "sh", "-c", t.Cmd)
	c := exec.CommandContext(ctx, "podman", args...)
	c.Env = env
	c.Stdout, c.Stderr = out, out
	c.WaitDelay = 5 * time.Second
	status := "başarılı"
	if err := c.Run(); err != nil {
		status = "HATA: " + err.Error()
		alert(app+" görevi başarısız: "+t.Cmd, "Çıktı panelde.")
	}
	taskMu.Lock()
	defer taskMu.Unlock()
	delete(taskRunning, key)
	l := readTasks(app) // bu arada silinmiş olabilir
	for i := range l {
		if l[i].ID == t.ID {
			l[i].Last, l[i].Status, l[i].Output = time.Now(), status, string(out.b)
			writeTasks(app, l)
		}
	}
}

func runTasks() {
	for {
		time.Sleep(30 * time.Second)
		if exists(downFile) {
			continue
		}
		for _, a := range installed() {
			if stepOf(a.Name) != "" || exists(stopMark(a.Name)) {
				continue // yedek/yayın sürüyor ya da uygulama elle durdurulmuş
			}
			taskMu.Lock()
			l := readTasks(a.Name)
			taskMu.Unlock()
			for _, t := range l {
				if taskDue(t, time.Now()) {
					go runTask(a.Name, t)
				}
			}
		}
	}
}

func taskList(w http.ResponseWriter, r *http.Request) {
	app := r.URL.Query().Get("ad")
	if !nameRe.MatchString(app) {
		http.Error(w, "geçersiz ad", 400)
		return
	}
	taskMu.Lock()
	defer taskMu.Unlock()
	json.NewEncoder(w).Encode(readTasks(app))
}

func taskChange(w http.ResponseWriter, r *http.Request) {
	app, op, id := r.PostFormValue("ad"), r.PostFormValue("islem"), r.PostFormValue("id")
	if !nameRe.MatchString(app) {
		http.Error(w, "geçersiz ad", 400)
		return
	}
	a, err := load(filepath.Join(appsDir, app))
	if err != nil {
		http.Error(w, "uygulama bulunamadı", 400)
		return
	}
	taskMu.Lock()
	defer taskMu.Unlock()
	l := readTasks(app)
	i := slices.IndexFunc(l, func(t Task) bool { return t.ID == id })
	switch {
	case op == "ekle":
		t := Task{ID: strconv.FormatInt(time.Now().UnixNano(), 36), Box: r.PostFormValue("kutu"),
			Cmd: strings.TrimSpace(r.PostFormValue("komut")), When: r.PostFormValue("zaman"), Last: time.Now()}
		own := slices.ContainsFunc(containers(a), func(u unit) bool { return u.Name == t.Box })
		if !own || t.Cmd == "" || len(t.Cmd) > 1000 || !validWhen(t.When) || len(l) >= 20 {
			err = errors.New("komut yazın; zaman 03:00 biçiminde ya da en az 5 (dakika) olmalı; en fazla 20 görev")
		} else {
			l = append(l, t)
		}
	case i < 0:
		err = errors.New("görev bulunamadı")
	case op == "sil":
		l = slices.Delete(l, i, i+1)
	case op == "calistir":
		go runTask(app, l[i])
		fmt.Fprint(w, "Görev başlatıldı")
		return
	default:
		err = errors.New("bilinmeyen işlem")
	}
	if err == nil {
		err = writeTasks(app, l)
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
	}
}
