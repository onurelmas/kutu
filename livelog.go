package main

import (
	"context"
	"net/http"
	"os/exec"
	"time"
)

// logStream: konteyner logunu akıtır (indir=1 ise dosya olarak verir)
func logStream(w http.ResponseWriter, r *http.Request) {
	name, download := r.URL.Query().Get("ad"), r.URL.Query().Get("indir") != ""
	mu.Lock()
	_, known := states[name]
	mu.Unlock()
	if !known {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	args := []string{"logs", "--tail", "500", "-f", name}
	if download {
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.log"`)
		args = []string{"logs", name}
	}
	session := token(r)
	go func() { // oturum bitince akış da biter
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
				if !valid(session, false) {
					cancel()
				}
			}
		}
	}()
	f, _ := w.(http.Flusher)
	out := &live{w, f}
	c := exec.CommandContext(ctx, "podman", args...)
	c.Stdout, c.Stderr = out, out
	c.WaitDelay = time.Second
	c.Run()
}
