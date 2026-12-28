package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Süren işlemin adımı: hem çıktıya yazılır hem panelde durumun yerine gösterilir.
// Dosya kullanılır çünkü işlemler ayrı bir kutud sürecinde çalışır.
func stepFile(app string) string { return filepath.Join(appsDir, "."+app+".islem") }

func step(app, msg string) {
	fmt.Println("→", app+":", msg)
	stepNow = msg
	os.WriteFile(stepFile(app), []byte(msg), 0600)
}

func clearStep(app string) { os.Remove(stepFile(app)) }

// stepOf: yarıda kalmış eski kayıtlar 30 dakika sonra yok sayılır
func stepOf(app string) string {
	st, err := os.Stat(stepFile(app))
	if err != nil || time.Since(st.ModTime()) > 30*time.Minute {
		return ""
	}
	b, _ := os.ReadFile(stepFile(app))
	return "⏳ " + string(b)
}
