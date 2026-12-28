package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// updateImages: hazır imajların etiketi değiştiyse yeni özete geçer; açılmazsa kod
// ve veri eski haline döner. Yalnızca panelden onayla çağrılır. Kilit çağırandadır.
func updateImages(app string) error {
	dir := filepath.Join(appsDir, app)
	a, err := load(dir)
	if err != nil {
		return err
	}
	old := images(dir, a)
	next := slices.Clone(old)
	for i, s := range a.Services {
		if s.Image == "" || strings.Contains(s.Image, "@") {
			continue
		}
		if next[i], err = digestOf(s.Image); err != nil {
			return err
		}
		if next[i] != old[i] {
			fmt.Println(s.Name, "için yeni imaj:", next[i])
		}
	}
	if slices.Equal(old, next) {
		fmt.Println("Hazır imajlar güncel.")
		return nil
	}
	if exists(stopMark(app)) {
		return errors.New("önce uygulamayı başlatın")
	}
	save := func(l []string) error {
		b, err := yaml.Marshal(l)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, ".imajlar.yaml"), b, 0600)
	}
	stage, err := backup(app, "imaj-guncelleme-oncesi", false)
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	defer afterBackup(stage, "imaj-guncelleme-oncesi")
	if err := remove(dir); err != nil {
		return err
	}
	if err = save(next); err == nil {
		if err = start(dir); err == nil {
			step(app, "sağlık kontrolü yapılıyor")
			err = verify(a, "kutu-")
		}
	}
	if err == nil {
		return nil
	}
	step(app, "yeni imaj açılmadı – eskisine dönülüyor")
	back := errors.Join(remove(dir), save(old))
	if back == nil {
		back = restoreData(a, a.Name, stage)
	}
	if back == nil {
		back = start(dir)
	}
	return errors.Join(fmt.Errorf("yeni imaj açılmadı: %w", err), back)
}
