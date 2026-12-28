package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Gösterge paneli ölçümleri: dakikalık örnekler 24 saat, 15 dakikalık ortalamalar 30 gün saklanır.
type use struct {
	CPU float64 `json:"cpu"` // tüm sunucunun yüzdesi
	RAM float64 `json:"ram"` // bayt
	RX  float64 `json:"rx"`  // bayt/saniye
	TX  float64 `json:"tx"`
}

type sample struct {
	T    int64          `json:"t"`
	CPU  float64        `json:"cpu"`
	RAM  float64        `json:"ram"` // yüzde
	Disk float64        `json:"disk"`
	RX   float64        `json:"rx"` // bayt/saniye
	TX   float64        `json:"tx"`
	Apps map[string]use `json:"uyg,omitempty"`
}

type history struct{ Fine, Coarse []sample }

var (
	histMu   sync.Mutex
	hist     history
	appDisks map[string]int64
)

const histFile = dataDir + "/olcum.json"

// average: örneklerin ortalaması; uygulama o anda yoksa sıfır sayılır
func average(l []sample) sample {
	out := sample{T: l[len(l)-1].T, Apps: map[string]use{}}
	n := float64(len(l))
	for _, s := range l {
		out.CPU += s.CPU / n
		out.RAM += s.RAM / n
		out.Disk += s.Disk / n
		out.RX += s.RX / n
		out.TX += s.TX / n
		for name, u := range s.Apps {
			a := out.Apps[name]
			a.CPU += u.CPU / n
			a.RAM += u.RAM / n
			a.RX += u.RX / n
			a.TX += u.TX / n
			out.Apps[name] = a
		}
	}
	return out
}

// bucket: zaman dilimlerine göre seyreltir
func bucket(l []sample, from, width int64) []sample {
	out := []sample{}
	start := 0
	for i := range l {
		if i+1 == len(l) || l[i+1].T/width != l[i].T/width {
			if l[i].T >= from {
				out = append(out, average(l[start:i+1]))
			}
			start = i + 1
		}
	}
	return out
}

// cgroupUse: konteynerin toplam CPU süresi (mikrosaniye) ve kullandığı bellek
func cgroupUse(pid string) (cpu, ram float64) {
	b, err := os.ReadFile("/proc/" + pid + "/cgroup")
	if err != nil {
		return
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	num := func(s string) float64 { n, _ := strconv.ParseFloat(strings.TrimSpace(s), 64); return n }
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.SplitN(line, ":", 3)
		if len(f) != 3 || f[2] == "/" {
			continue
		}
		switch {
		case f[0] == "0" && f[1] == "": // cgroup v2
			dir := "/sys/fs/cgroup" + f[2]
			if v := field(read(dir+"/cpu.stat"), "usage_usec"); v > 0 {
				cpu = v
			}
			if v := num(read(dir + "/memory.current")); v > 0 {
				ram = max(0, v-field(read(dir+"/memory.stat"), "inactive_file"))
			}
		case strings.Contains(f[1], "cpuacct"): // v1 (bazı WSL kurulumları)
			if v := num(read("/sys/fs/cgroup/cpuacct" + f[2] + "/cpuacct.usage")); v > 0 {
				cpu = v / 1000
			}
		case f[1] == "memory":
			dir := "/sys/fs/cgroup/memory" + f[2]
			if v := num(read(dir + "/memory.usage_in_bytes")); v > 0 {
				ram = max(0, v-field(read(dir+"/memory.stat"), "total_inactive_file"))
			}
		}
	}
	return
}

func field(text, key string) float64 {
	for _, line := range strings.Split(text, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == key {
			n, _ := strconv.ParseFloat(f[1], 64)
			return n
		}
	}
	return 0
}

func collect() {
	if b, err := os.ReadFile(histFile); err == nil {
		histMu.Lock()
		json.Unmarshal(b, &hist)
		histMu.Unlock()
	}
	type counter struct{ cpu, rx, tx float64 }
	prev := map[string]counter{}
	hostRx, hostTx := procNet("self", hostNIC)
	busy, total := cpuTimes()
	last := time.Now()
	time.Sleep(5 * time.Second)
	for n := 0; ; n++ {
		owner := map[string]string{}
		args := []string{"inspect", "-f", "{{.Name}} {{.State.Pid}}"}
		apps := installed()
		for _, a := range apps {
			for _, u := range containers(a) {
				owner[u.Name] = a.Name
				args = append(args, u.Name)
			}
		}
		var out []byte
		if len(owner) > 0 {
			out, _ = exec.Command("podman", args...).Output() // olmayan konteyner varsa diğerleri yine yazılır
		}
		now := time.Now()
		elapsed := float64(now.Sub(last).Microseconds())
		b2, t2 := cpuTimes()
		s := sample{T: now.Unix(), Apps: map[string]use{}}
		if t2 > total {
			s.CPU = 100 * float64(b2-busy) / float64(t2-total)
		}
		if used, all := memUsage(); all > 0 {
			s.RAM = 100 * float64(used) / float64(all)
		}
		_, _, pct := diskUsage()
		s.Disk = float64(pct)
		rx, tx := procNet("self", hostNIC)
		s.RX, s.TX = rate(rx, hostRx, elapsed/1e6), rate(tx, hostTx, elapsed/1e6)
		hostRx, hostTx = rx, tx
		seen := map[string]counter{}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) != 2 || owner[f[0]] == "" || f[1] == "0" {
				continue
			}
			cpu, ram := cgroupUse(f[1])
			key := f[0] + " " + f[1] // yeniden başlayan konteynerin sayacı sıfırdan başlar
			c := counter{cpu: cpu}
			c.rx, c.tx = procNet(f[1], func(n string) bool { return n != "lo" })
			seen[key] = c
			u := s.Apps[owner[f[0]]]
			u.RAM += ram
			if old, ok := prev[key]; ok {
				u.CPU += 100 * rate(cpu, old.cpu, elapsed) / float64(runtime.NumCPU())
				u.RX += rate(c.rx, old.rx, elapsed/1e6)
				u.TX += rate(c.tx, old.tx, elapsed/1e6)
			}
			s.Apps[owner[f[0]]] = u
		}
		prev, busy, total, last = seen, b2, t2, now

		histMu.Lock()
		hist.Fine = append(hist.Fine, s)
		if len(hist.Fine) > 1440 {
			hist.Fine = hist.Fine[len(hist.Fine)-1440:]
		}
		if k := len(hist.Coarse); k == 0 || s.T-hist.Coarse[k-1].T >= 900 {
			from := s.T - 900
			i := len(hist.Fine) - 1
			for i > 0 && hist.Fine[i-1].T > from {
				i--
			}
			hist.Coarse = append(hist.Coarse, average(hist.Fine[i:]))
		}
		for len(hist.Coarse) > 0 && s.T-hist.Coarse[0].T > 30*86400 {
			hist.Coarse = hist.Coarse[1:]
		}
		var avg sample
		if k := len(hist.Fine); k >= alarmSamples {
			avg = average(hist.Fine[k-alarmSamples:])
		}
		var save []byte
		if n%5 == 0 {
			save, _ = json.Marshal(hist)
		}
		histMu.Unlock()
		if n >= alarmSamples { // açılışta eski örneklerle uyarma
			alarm(avg)
		}
		if save != nil && os.WriteFile(histFile+".yeni", save, 0600) == nil {
			os.Rename(histFile+".yeni", histFile)
		}

		if n%30 == 0 { // disk gezmek pahalı: 30 dakikada bir
			sizes := map[string]int64{}
			for _, a := range apps {
				for _, u := range containers(a) {
					sizes[a.Name] += containerBytes(a.Name, u)
				}
			}
			histMu.Lock()
			appDisks = sizes
			histMu.Unlock()
		}
		time.Sleep(time.Minute)
	}
}

func dashboard(w http.ResponseWriter, r *http.Request) {
	span := map[string]int64{"1s": 3600, "24s": 86400, "7g": 7 * 86400, "30g": 30 * 86400}[r.URL.Query().Get("aralik")]
	if span == 0 {
		span = 86400
	}
	names := []string{}
	for _, a := range installed() {
		names = append(names, a.Name)
	}
	used, all := memUsage()
	du, dt, dp := diskUsage()
	histMu.Lock()
	defer histMu.Unlock()
	src := hist.Fine
	if span > 86400 {
		src = hist.Coarse
	}
	now := sample{}
	if len(hist.Fine) > 0 {
		now = hist.Fine[len(hist.Fine)-1]
	}
	width := max(span/180, 60)
	json.NewEncoder(w).Encode(map[string]any{
		"simdi": now, "gecmis": bucket(src, time.Now().Unix()-span, width), "aralik": span, "adim": width,
		"ramKullanilan": used, "ramToplam": all, "diskKullanilan": du, "diskToplam": dt, "diskYuzde": dp,
		"cekirdek": runtime.NumCPU(), "uygulamalar": names, "diskler": appDisks,
	})
}

// netBytes: /proc/.../net/dev içeriğinden alınan ve gönderilen bayt toplamı
func netBytes(text string, keep func(string) bool) (rx, tx float64) {
	for _, line := range strings.Split(text, "\n") {
		name, rest, ok := strings.Cut(line, ":")
		f := strings.Fields(rest)
		if !ok || len(f) < 9 || !keep(strings.TrimSpace(name)) {
			continue
		}
		r, _ := strconv.ParseFloat(f[0], 64)
		t, _ := strconv.ParseFloat(f[8], 64)
		rx, tx = rx+r, tx+t
	}
	return
}

// hostNIC: sunucunun dış arayüzleri; konteyner köprüleri iki kez sayılmasın
func hostNIC(name string) bool {
	for _, p := range []string{"lo", "podman", "veth", "cni", "docker", "br-", "virbr", "tun", "wg", "tailscale"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

func procNet(pid string, keep func(string) bool) (float64, float64) {
	b, _ := os.ReadFile("/proc/" + pid + "/net/dev")
	return netBytes(string(b), keep)
}

// rate: sayaç sıfırlanmışsa 0 döner
func rate(now, before, seconds float64) float64 {
	if now < before || seconds <= 0 {
		return 0
	}
	return (now - before) / seconds
}
