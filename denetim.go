package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

// dataPath: "veri" yalnızca konteyner içindeki bir klasör olabilir. ':' içeren değer
// sunucudaki bir klasörü bağlardı.
func dataPath(p string) bool {
	return strings.HasPrefix(p, "/") && filepath.Clean(p) != "/" && !strings.Contains(p, ":") &&
		strings.IndexFunc(p, unicode.IsControl) < 0
}

// resources: uygulamanın sunucuda kullandığı konteyner ve birim adları
func resourceNames(a App) []string {
	var l []string
	for _, u := range containers(a) {
		l = append(l, "konteyner "+u.Name)
	}
	for _, v := range volumes(a) {
		l = append(l, "birim "+v)
	}
	return l
}

// nameClash: "blog-db"+"main" ile "blog"+"db-main" aynı adı üretir; biri ötekinin verisini bağlardı
func nameClash(a App) error {
	if strings.HasPrefix(a.Name, "deneme-") && !exists(filepath.Join(appsDir, a.Name)) {
		return fmt.Errorf("uygulama adı 'deneme-' ile başlayamaz")
	}
	used := map[string]string{}
	for _, o := range installed() {
		if o.Name != a.Name {
			for _, n := range resourceNames(o) {
				used[n] = o.Name
			}
		}
	}
	for _, n := range resourceNames(a) {
		if who, ok := used[n]; ok {
			return fmt.Errorf("ad çakışması: %s zaten '%s' uygulamasının; uygulama ya da servis adını değiştir", n, who)
		}
	}
	return nil
}
