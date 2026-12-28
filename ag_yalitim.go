package main

import (
	"fmt"
	"os/exec"
	"strings"
)

// makeNet: diğer uygulama ağlarından yalıtılmış ağ kurar. Eski, yalıtımsız ağ
// boştaysa yeniden kurulur (kullanımdaysa "network rm" başarısız olur ve ağ kalır).
func makeNet(name string) error {
	if netIsolated(name) {
		return nil
	}
	exec.Command("podman", "network", "rm", name).Run()
	if err := podman("network", "create", "--ignore", "--opt", "isolate=true", name); err != nil {
		fmt.Println("UYARI: bu Podman ağ yalıtımını desteklemiyor, ağ yalıtımsız kurulacak:", name)
		return podman("network", "create", "--ignore", name)
	}
	if !netIsolated(name) {
		fmt.Println("UYARI:", name, "ağı yalıtımsız. Ona bağlanan uygulamalarda bağlantıyı kaldırın, bunu Yeniden kur yapın, bağlantıyı geri ekleyin.")
	}
	return nil
}

// bindAddr: port, panelden "ağa aç" seçilmedikçe yalnızca bu bilgisayarda dinlenir
func bindAddr(s Service) string {
	if s.Open {
		return ""
	}
	return "127.0.0.1"
}

func netIsolated(name string) bool {
	out, _ := exec.Command("podman", "network", "inspect", "-f", `{{index .Options "isolate"}}`, name).Output()
	v := strings.TrimSpace(string(out))
	return v == "true" || v == "strict"
}
