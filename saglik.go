package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type finding struct {
	Name   string `json:"ad"`
	OK     bool   `json:"iyi"`
	Detail string `json:"ayrinti"`
	Fix    string `json:"islem"` // panelde çözüm düğmesi: yedekle, yeniden-kur, dogrula
	App    string `json:"app"`
}

func age(file string) (time.Duration, bool) {
	st, err := os.Stat(file)
	if err != nil {
		return 0, false
	}
	return time.Since(st.ModTime()), true
}

// openPort: konteyner portu tüm arayüzlerde mi yayınlanmış
func openPort(bindings string) bool {
	var m map[string][]struct{ HostIp, HostPort string }
	json.Unmarshal([]byte(bindings), &m)
	for _, l := range m {
		for _, b := range l {
			if b.HostIp == "" || b.HostIp == "0.0.0.0" || b.HostIp == "::" {
				return true
			}
		}
	}
	return false
}

func healthReport() []finding {
	var l []finding
	add := func(name string, ok bool, detail, fix, app string) {
		if ok {
			detail, fix = "tamam", ""
		}
		l = append(l, finding{name, ok, detail, fix, app})
	}
	for _, tool := range []string{"podman", "kopia"} {
		_, err := exec.LookPath(tool)
		add(tool, err == nil, "kurulu değil: sunucuda install.sh'i yeniden çalıştırın", "", "")
	}
	hasTini := false
	for _, p := range []string{"/usr/libexec/podman/catatonit", "/usr/bin/catatonit", "/usr/local/libexec/podman/catatonit", "/usr/lib/podman/catatonit"} {
		hasTini = hasTini || exists(p)
	}
	add("catatonit", hasTini, "yok: konteynerler zorla kapanabilir", "", "")
	if exists("/run/systemd/system") {
		err := exec.Command("systemctl", "is-active", "--quiet", "kutu-kapanis").Run()
		add("Düzgün kapanma birimi", err == nil, "çalışmıyor: install.sh'i yeniden çalıştırın", "", "")
	}
	_, _, pct := diskUsage()
	add("Disk", pct < 80, fmt.Sprintf("%%%d dolu", pct), "", "")
	if offsitePath() == "" {
		add("Dış yedek", false, "tanımlı değil: sunucu bozulursa yedekler de gider (Ayarlar)", "", "")
	} else {
		add("Dış yedek", !offsiteBroken(), "disk bağlı değil ya da son aktarım başarısız", "", "")
	}
	d, ok := age(verifyMark)
	add("Yedek doğrulama", ok && d < 8*24*time.Hour, "son 8 günde doğrulama yok", "dogrula", "")

	for _, a := range installed() {
		d, ok := age(lastMark(a.Name))
		add(a.Name+": son yedek", ok && d < 48*time.Hour, "son 48 saatte yedek yok", "yedekle", a.Name)
		if exists(stopMark(a.Name)) {
			continue
		}
		add(a.Name+": ağ yalıtımı", netIsolated("kutu-"+a.Name), "ağ yalıtımsız", "yeniden-kur", a.Name)
		for _, u := range containers(a) {
			out, err := exec.Command("podman", "inspect", "-f", "{{.Path}}|{{json .HostConfig.PortBindings}}", u.Name).Output()
			if err != nil {
				add(u.Name, false, "konteyner yok", "yeniden-kur", a.Name)
				continue
			}
			path, ports, _ := strings.Cut(strings.TrimSpace(string(out)), "|")
			if u.Svc.Image == "" && u.Svc.Restrict != "gevsek" {
				add(u.Name+": başlatıcı", strings.Contains(path, "podman-init"), "başlatıcısız kurulmuş", "yeniden-kur", a.Name)
			}
			if !u.Svc.Open && u.Svc.Port > 0 && u.Svc.Count == 0 {
				add(u.Name+": port", !openPort(ports), "ağa açık kalmış", "yeniden-kur", a.Name)
			}
		}
		if exists(filepath.Join(appsDir, a.Name, "kutu.yaml")) {
			for _, f := range appChecks(a) {
				add(f.Name, f.OK, f.Detail, f.Fix, f.App)
			}
		}
	}
	return l
}

func healthPage(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(healthReport()) }
