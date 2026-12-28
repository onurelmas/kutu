package main

import (
	"log"
	"os"
	"path/filepath"
	"time"
)

// sweep: desene uyan ve maxAge süresinden eski dosya ve klasörleri siler
func sweep(pattern string, maxAge time.Duration) {
	l, _ := filepath.Glob(pattern)
	for _, p := range l {
		if st, err := os.Lstat(p); err == nil && time.Since(st.ModTime()) > maxAge {
			if err := os.RemoveAll(p); err != nil {
				log.Print("geçici dosya silinemedi: ", err)
			}
		}
	}
}

// cleanTemp: yarıda kesilen işlerden kalanlar (parola ve veri içerebilirler)
func cleanTemp() {
	// Derleme kilitsiz çalışır; süren bir yüklemeye dokunmamak için yaş sınırı var
	const old = 6 * time.Hour
	sweep(filepath.Join(appsDir, ".yeni-*"), old)
	sweep(filepath.Join(os.TempDir(), "kutu-*.zip"), old)
	sweep(filepath.Join(os.TempDir(), "kutu-dene-*"), old)
	sweep(filepath.Join(uploadDir, "*"), old)
	sweep(filepath.Join(exportDir, "*"), time.Hour)
	// Bu alanlar yalnızca kilit altında kullanılır: kilit bizdeyse hepsi artıktır
	unlock, err := lock()
	if err != nil {
		log.Print(err)
		return
	}
	defer unlock()
	for _, p := range []string{stageDir, backDir, repoDir + ".yeni"} {
		if err := os.RemoveAll(p); err != nil {
			log.Print("geçici klasör silinemedi: ", err)
		}
	}
}
