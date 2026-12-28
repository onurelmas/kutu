package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// /run açılışta boşalır: bilgisayar yeniden başlayınca uygulamalar kendiliğinden açılır.
// İşaret varken gözcü konteynerleri yeniden başlatmaz.
var downFile = "/run/kutu-kapali"

const downText = "kapalı – güvenli durdurma yapıldı"

// stopOrder: başka uygulamaya bağlanan (ör. web) önce, bağlanılan (ör. veritabanı) sonra
func stopOrder(apps []App) []App {
	links := func(a App) (n int) {
		for _, s := range a.Services {
			n += len(s.Links)
		}
		return
	}
	slices.SortStableFunc(apps, func(a, b App) int { return links(b) - links(a) })
	return apps
}

// shutdownAll: tüm konteynerleri kendi süreleri içinde durdurur, durdurma işareti bırakmaz
func shutdownAll() error {
	// Kilidi beklemeden önce yazılır ki gözcü araya girip bir şey başlatmasın
	if err := os.WriteFile(downFile, nil, 0600); err != nil {
		return err
	}
	return withLock(func() error {
		var apps []App
		dirs, _ := filepath.Glob(filepath.Join(appsDir, "*"))
		for _, d := range dirs {
			if strings.HasPrefix(filepath.Base(d), ".") {
				continue
			}
			if a, err := load(d); err == nil {
				apps = append(apps, a)
			}
		}
		var errs []error
		for _, a := range stopOrder(apps) {
			up := containers(a)
			slices.Reverse(up)
			for _, u := range up {
				note := ""
				built := false // hazır imajların kendi kapanma düzeni vardır
				for _, s := range a.Services {
					built = built || (s.Image == "" && strings.HasPrefix(u.Name, cname("kutu-", a.Name, s.Name, 0)))
				}
				if built && !hasInit(u.Name) {
					note = "(başlatıcısız kurulmuş; zorla kapanırsa Ayrıntı sayfasında “Yeniden kur”)"
				}
				fmt.Println("→ durduruluyor:", u.Name, note)
				errs = append(errs, podman("stop", "--ignore", u.Name))
			}
		}
		return errors.Join(errs...)
	})
}

func startAll() error {
	if err := os.Remove(downFile); err != nil && !os.IsNotExist(err) {
		return err
	}
	fmt.Println("Uygulamalar birkaç saniye içinde yeniden başlatılacak.")
	return nil
}
