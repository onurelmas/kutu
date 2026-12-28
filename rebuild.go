package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const offsiteFail = dataDir + "/.dis-hata"

// hasInit: konteyner sinyal ileten başlatıcıyla mı kurulmuş (ayarlar ancak kurulurken uygulanır)
func hasInit(name string) bool {
	out, err := exec.Command("podman", "inspect", "-f", "{{.Path}}", name).Output()
	return err == nil && strings.Contains(string(out), "podman-init")
}

// rebuild: aynı sürüm ve veriyle konteynerleri güncel ayarlarla yeniden kurar. Kilit çağırandadır.
func rebuild(app string) error {
	dir := filepath.Join(appsDir, app)
	stage, err := backup(app, "yeniden-kurulum-oncesi", false)
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	step(app, "konteynerler yeniden kuruluyor")
	if err := remove(dir); err != nil {
		return err
	}
	if err := moveSecrets(dir); err != nil {
		return err
	}
	os.Remove(stopMark(app))
	if err := start(dir); err != nil {
		return err
	}
	a, err := load(dir)
	if err != nil {
		return err
	}
	for i, s := range a.Services {
		name := cname("kutu-", a.Name, s.Name, 0)
		if a.Services[i].Image == "" && s.Restrict != "gevsek" && !hasInit(name) {
			fmt.Println("UYARI:", name, "başlatıcısız kuruldu (catatonit bulunamadı). Durdururken zorla kapanabilir.")
		}
	}
	return nil
}

// offsiteBroken: dış hedef ayarlı ama disk yok ya da son aktarım başarısız
func offsiteBroken() bool {
	p := offsitePath()
	return p != "" && (!exists(filepath.Join(p, "kopia.repository.f")) || exists(offsiteFail))
}
