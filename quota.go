package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Yerel ve dış depo ayrı depolardır; her birinin kendi MB sınırı vardır.
const (
	offsiteConf = dataDir + "/kopia-dis.config"
	limitLocal  = dataDir + "/sinir"
	limitFar    = dataDir + "/dis-sinir"
)

func limitMB(file string) int64 {
	b, _ := os.ReadFile(file)
	n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n // 0: sınırsız
}

func saveLimit(file, v string) error {
	if v == "" {
		v = "0"
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 || (n > 0 && n < 100) {
		return errors.New("sınır 0 (sınırsız) ya da en az 100 MB olmalı")
	}
	return os.WriteFile(file, []byte(v), 0600)
}

func dirSize(p string) (n int64) {
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, e := d.Info(); e == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return
}

func offsitePath() string {
	b, _ := os.ReadFile(offsiteFile)
	return strings.TrimSpace(string(b))
}

// openOffsite: dış depoya bağlanır; klasör boşsa önce mevcut yedekler kopyalanır
func openOffsite(p string) error {
	os.Remove(offsiteConf)
	if !exists(filepath.Join(p, "kopia.repository.f")) {
		if err := syncTo(p); err != nil {
			return err
		}
	}
	if err := kopiaAt(offsiteConf, "repository", "connect", "filesystem", "--path="+p).Run(); err != nil {
		return fmt.Errorf("klasörde başka bir sunucuya ait depo olabilir: %w", err)
	}
	return nil
}

// prune: sınır aşıldıysa en eski yedekleri siler. Her uygulamanın son yedeği kalır.
func prune(conf, repoPath, limitFile string) error {
	max := limitMB(limitFile) * 1000 * 1000
	for round := 0; max > 0 && dirSize(repoPath) > max && round < 8; round++ {
		out, err := kopiaAt(conf, "snapshot", "list", "--all", "--json").Output()
		if err != nil {
			return err
		}
		var l []Snapshot
		if err := json.Unmarshal(out, &l); err != nil {
			return err
		}
		sort.Slice(l, func(i, j int) bool { return l[i].Time.After(l[j].Time) })
		seen := map[string]bool{}
		var old []string // yeniden eskiye
		for _, s := range l {
			if seen[s.Source.Path] {
				old = append(old, s.ID)
			}
			seen[s.Source.Path] = true
		}
		if len(old) == 0 {
			fmt.Println("UYARI: yalnızca son yedekler kaldı ama boyut sınırın üstünde. Sınırı yükselt.")
			return nil
		}
		for _, id := range old[len(old)-(len(old)+3)/4:] { // en eski çeyrek
			if err := kopiaAt(conf, "snapshot", "delete", id, "--delete").Run(); err != nil {
				return err
			}
		}
		kopiaAt(conf, "maintenance", "set", "--owner=me").Run()
		// Depoyu yalnız Kutu kullanır ve kilit bizde, bu yüzden bekleme süresi atlanabilir
		if err := kopiaAt(conf, "maintenance", "run", "--full", "--safety=none").Run(); err != nil {
			return err
		}
		fmt.Println("Boyut sınırı: en eski yedekler silindi.")
	}
	return nil
}

// afterBackup: dış depoya da yedekler ve iki deponun sınırını uygular
func afterBackup(stage, reason string) {
	warn := func(err error) {
		if err != nil {
			fmt.Println("UYARI:", err)
			alert("Yedekleme uyarısı", err.Error())
		}
	}
	warn(applyKeep(repoConf))
	warn(prune(repoConf, repoDir, limitLocal))
	p := offsitePath()
	if p == "" {
		return
	}
	if !exists(filepath.Join(p, "kopia.repository.f")) {
		os.WriteFile(offsiteFail, nil, 0600)
		warn(fmt.Errorf("yerel yedek alındı ama dış hedef yok (disk bağlı mı?): %s", p))
		return
	}
	if !exists(offsiteConf) {
		if err := openOffsite(p); err != nil {
			warn(err)
			return
		}
	}
	warn(applyKeep(offsiteConf))
	if err := kopiaAt(offsiteConf, "snapshot", "create", stage, "--description="+reason).Run(); err != nil {
		os.WriteFile(offsiteFail, nil, 0600)
		warn(fmt.Errorf("dış hedefe yedeklenemedi: %w", err))
		return
	}
	os.Remove(offsiteFail)
	fmt.Println("Dış hedefe de yedeklendi.")
	warn(prune(offsiteConf, p, limitFar))
}
