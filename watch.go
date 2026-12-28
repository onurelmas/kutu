package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// lock: komutlar ile gözcünün aynı anda konteynerlere dokunmasını önler
func lock() (func(), error) {
	if err := os.MkdirAll(appsDir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(appsDir, ".kilit"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func stopMark(app string) string { return filepath.Join(appsDir, "."+app+".durdu") }

type state struct {
	fails    int       // art arda başarısız sağlık kontrolü
	restarts int       // yeniden başlatma sayısı (bekleme süresi için)
	last     time.Time // son yeniden başlatma
	text     string
	down     bool // çökme bildirildi, düzelme bekleniyor
	healed   bool // bu turda düzeldi
}

var (
	mu     sync.Mutex
	states = map[string]*state{}
)

func healthy(host string, s Service) bool {
	c := http.Client{Timeout: 5 * time.Second}
	r, err := c.Get(fmt.Sprintf("http://%s:%d/%s", host, s.Port, strings.TrimPrefix(s.Health, "/")))
	if err != nil {
		return false
	}
	io.Copy(io.Discard, io.LimitReader(r.Body, 4096))
	r.Body.Close()
	return r.StatusCode < 400
}

func check(name string, s Service, st *state) {
	out, _ := exec.Command("podman", "inspect", "-f", "{{.State.Running}}", name).Output()
	verb := "start"
	if strings.TrimSpace(string(out)) == "true" {
		host, port := "127.0.0.1", hostPort(s)
		if s.Count > 0 { // dengelenen kopyalar tek tek, kendi IP'sinden sınanır
			host, port = containerIP(name), s.Port
		}
		if s.Health == "" || s.Port == 0 || (host != "" && healthy(host, Service{Port: port, Health: s.Health})) {
			// Bir dakika ayakta kalmadan "düzeldi" denmez
			if st.down && time.Since(st.last) > time.Minute {
				st.down, st.healed = false, true
			}
			st.fails, st.text = 0, "çalışıyor"
			if time.Since(st.last) > 10*time.Minute {
				st.restarts = 0
			}
			return
		}
		st.fails++
		st.text = fmt.Sprintf("cevap vermiyor (%d/3) – izleniyor, 3 olunca yeniden başlatılacak", st.fails)
		if st.fails < 3 {
			return
		}
		verb = "restart"
	}
	// Sürekli çökende bekleme 10 sn'den 5 dk'ya kadar uzar
	wait := min(10*time.Second<<min(st.restarts, 5), 5*time.Minute)
	if st.restarts > 0 && time.Since(st.last) < wait {
		st.text = fmt.Sprintf("UYARI: çalışmıyor – sürekli bozuluyor, %d sn sonra yeniden denenecek", int((wait-time.Since(st.last)).Seconds())+1)
		return
	}
	// Açılıştaki ilk başlatma çökme sayılmaz
	if st.text != "" && st.text != downText && !st.down {
		st.down = true
		go notifyNow(name+" çöktü veya cevap vermiyor", "Kutu yeniden başlatmayı deniyor. Düzelince ayrıca haber verilecek.")
	}
	st.restarts++
	st.last, st.fails = time.Now(), 0
	log.Printf("%s: %s (%d. deneme)", name, verb, st.restarts)
	// Panel, başlatma sürerken de ne yapıldığını göstersin
	doing := "çalışmıyor – yeniden başlatılıyor"
	if verb == "restart" {
		doing = "cevap vermiyor – yeniden başlatılıyor"
	}
	mu.Lock()
	if s := states[name]; s != nil {
		s.text = doing
	}
	mu.Unlock()
	if out, err := exec.Command("podman", verb, name).CombinedOutput(); err != nil {
		st.text = "UYARI: çalışmıyor – başlatılamadı, yeniden denenecek"
		log.Printf("%s: %s", name, out)
		return
	}
	st.text = "yeniden başlatıldı – kontrol ediliyor"
}

func tick() {
	unlock, err := lock()
	if err != nil {
		log.Print(err)
		return
	}
	defer unlock()
	entries, _ := os.ReadDir(appsDir)
	var healed, sick []string
	seen := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		a, err := load(filepath.Join(appsDir, e.Name()))
		if err != nil {
			log.Print(err)
			continue
		}
		_, err = os.Stat(stopMark(a.Name))
		stopped := err == nil
		for _, u := range containers(a) { // listedeki sırayla
			name, s := u.Name, u.Svc
			seen[name] = true
			mu.Lock()
			st := states[name]
			if st == nil {
				st = &state{}
				states[name] = st
			}
			cp := *st
			mu.Unlock()
			if exists(downFile) {
				cp = state{text: downText}
			} else if stopped {
				cp = state{text: "durduruldu"}
			} else {
				check(name, s, &cp)
			}
			if cp.healed {
				healed = append(healed, name)
				cp.healed = false
			}
			if cp.text != "çalışıyor" && cp.text != "durduruldu" {
				sick = append(sick, name+": "+cp.text)
			}
			mu.Lock()
			*st = cp
			mu.Unlock()
		}
	}
	// Silinen uygulamaların kayıtları kalmasın; terminal ve log bu listeye bakar
	mu.Lock()
	for n := range states {
		if !seen[n] {
			delete(states, n)
		}
	}
	mu.Unlock()
	if len(healed) > 0 {
		health := "Sistem sağlığı iyi: açık olan tüm uygulamalar çalışıyor."
		if _, _, pct := diskUsage(); pct >= 80 {
			health = fmt.Sprintf("Uygulamalar dışında dikkat: disk %%%d dolu.", pct)
		}
		if len(sick) > 0 {
			health = "Hâlâ sorunlu: " + strings.Join(sick, "; ")
		}
		go notifyNow(strings.Join(healed, ", ")+" düzeldi", health)
	}
}

func watch() {
	for {
		tick()
		time.Sleep(10 * time.Second)
	}
}
