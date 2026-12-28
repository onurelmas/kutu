package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
)

// testRepo: klasördeki yedek deposu bu anahtarla açılıyor mu (hiçbir şeyi değiştirmez)
func testRepo(path, key string) error {
	if !exists(filepath.Join(path, "kopia.repository.f")) {
		return errors.New("bu klasörde yedek deposu yok")
	}
	tmp, err := os.MkdirTemp("", "kutu-dene-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	c := exec.Command("kopia", "repository", "connect", "filesystem", "--path="+path, "--config-file="+tmp+"/c")
	c.Env = append(os.Environ(), "KOPIA_PASSWORD="+key, "KOPIA_CHECK_FOR_UPDATES=false",
		"KOPIA_CACHE_DIRECTORY="+tmp+"/cache", "KOPIA_LOG_DIR="+tmp+"/log")
	if c.Run() != nil {
		return errors.New("depo açılamadı: kurtarma anahtarı yanlış olabilir (Kopia kurulu mu?)")
	}
	return nil
}

// recoverAll: yedekteki, henüz kurulu olmayan her uygulamayı son yedeğinden kurar
func recoverAll() error {
	l, err := snapshots("")
	if err != nil {
		return err
	}
	last := map[string]Snapshot{}
	for _, s := range l {
		if s.Time.After(last[s.App].Time) {
			last[s.App] = s
		}
	}
	var names []string
	for n := range last {
		if nameRe.MatchString(n) && !exists(filepath.Join(appsDir, n)) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		fmt.Println("Geri yüklenecek uygulama yok.")
		return nil
	}
	slices.Sort(names)
	var failed []error
	// Bağlanılan uygulama henüz yoksa başlatma başarısız olabilir, bu yüzden ikinci tur var
	for round := 0; round < 2 && len(names) > 0; round++ {
		var again []string
		failed = nil
		for _, n := range names {
			fmt.Println("→", n, "geri yükleniyor")
			err := restore(n, last[n].ID)
			clearStep(n)
			if err != nil {
				fmt.Println("UYARI:", n, err)
				failed = append(failed, fmt.Errorf("%s: %w", n, err))
				again = append(again, n)
			}
		}
		names = again
	}
	return errors.Join(failed...)
}
