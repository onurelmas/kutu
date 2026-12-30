// Her işlem konsola sonucunu yazar: ✓ yapıldı, ✗ yapılamadı, ⚠ yapıldı ama sorunlu.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
)

var stepNow string // başarısızlıkta nerede kalındığını söylemek için

func done(format string, v ...any) { fmt.Printf("  ✓ "+format+"\n", v...) }

var actions = map[string]string{
	"sil": "silme", "durdur": "durdurma", "baslat": "başlatma", "yedekle": "yedekleme",
	"yayinla": "yayına alma", "geri": "önceki sürüme dönüş", "vazgec": "bekleyen sürümü kaldırma",
	"yeniden-kur": "yeniden kurma", "imaj-guncelle": "imaj güncelleme", "geri-yukle": "yedekten geri yükleme",
	"kopya": "kopya açma", "disa-aktar": "zip hazırlama", "kaynak": "kaynak ayarı", "ayarla": "ayar kaydı", "klasor": "klasör ayarı",
	"env": "değişken kaydı", "db-parola": "parola değiştirme", "kapat": "kapatma", "kurtar": "toplu geri yükleme",
	"dogrula": "yedek doğrulama", "dis-hedef": "dış yedek hedefi ayarı", "ice-aktar": "yedek içe aktarma",
	"yukle": "yükleme", "guncelle": "güncelleme",
}

// report: komutun son satırı. Yükleme soru sorup durabildiği için başarı satırını kendi yazar.
// false dönerse komut bu listede değildir.
func report(args []string, err error) bool {
	label := actions[args[0]]
	if label == "" {
		return false
	}
	subject := ""
	switch args[0] {
	case "kapat", "kurtar", "dogrula", "dis-hedef", "ice-aktar", "yukle":
	case "kopya":
		if len(args) > 3 {
			subject = args[3] + ": "
		}
	default:
		if len(args) > 1 {
			subject = args[1] + ": "
		}
	}
	switch {
	case err != nil:
		fmt.Printf("✗ %s%s başarısız: %v\n", subject, label, err)
		if stepNow != "" {
			fmt.Println("  Son başlayan adım:", stepNow)
		}
	case args[0] != "yukle" && args[0] != "guncelle":
		fmt.Printf("✓ %s%s tamamlandı\n", subject, label)
	}
	return true
}

func boxState(name string) string { // "true", "false" ya da konteyner yoksa ""
	out, err := exec.Command("podman", "inspect", "-f", "{{.State.Running}}", name).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func boxLabel(a App, u unit) string {
	if u.Svc.Count > 1 {
		return fmt.Sprintf("%s (%d)", u.Svc.Name, u.Index+1)
	}
	return u.Svc.Name
}

// stopBox: durdurur ve ne olduğunu yazar. Zorla kapanma başarı gibi gösterilmez.
func stopBox(name, label string) error {
	switch boxState(name) {
	case "":
		done("%s: çalışan konteyner yok", label)
		return nil
	case "false":
		done("%s zaten kapalıydı", label)
		return nil
	}
	out, err := exec.Command("podman", "stop", "--ignore", name).CombinedOutput()
	os.Stdout.Write(out)
	switch {
	case err != nil:
		fmt.Printf("  ✗ %s kapatılamadı\n", label)
		return fmt.Errorf("%s kapatılamadı: %w", label, err)
	case strings.Contains(string(out), "StopSignal"):
		fmt.Printf("  ⚠ %s süresinde kapanmadı, zorla kapatıldı\n", label)
	default:
		done("%s kapatıldı", label)
	}
	return nil
}

// deleteApp: önce kapatır, sonra siler. Görev ve ayarlar ancak konteynerler gidince silinir.
func deleteApp(a App, dir string) error {
	rememberSlots(a) // kalan veri yeniden kurulumda doğru yola bağlansın
	units := containers(a)
	slices.Reverse(units)
	for _, u := range units {
		label := boxLabel(a, u)
		if err := stopBox(u.Name, label); err != nil {
			return err
		}
		if err := podman("rm", "-f", "--ignore", u.Name); err != nil {
			fmt.Printf("  ✗ %s silinemedi\n", label)
			return fmt.Errorf("%s silinemedi: %w", label, err)
		}
		removeSecrets(u.Name, u.Svc)
		done("%s silindi", label)
	}
	// Uygulama tamamen silinmeden önce ona ait host ACL izinlerini geri al.
	// ACL geri alma başarısızsa ayar kaydını silme; daha sonra yeniden denenebilsin.
	if err := revokeAppACL(a.Name); err != nil {
		return fmt.Errorf("konteynerler durduruldu ama sunucu klasörü izinleri geri alınamadı: %w", err)
	}
	var errs []error
	for _, p := range []string{taskFile(a.Name), settingFile(a.Name), stopMark(a.Name), candidate(a.Name), previous(a.Name), dir} {
		errs = append(errs, os.RemoveAll(p))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("konteynerler silindi ama dosyalar silinemedi: %w", err)
	}
	done("uygulama dosyaları, ayarları ve görevleri silindi")
	var kept []string
	for _, v := range volumes(a) {
		if volumeExists(v) {
			kept = append(kept, v)
		}
	}
	if len(kept) > 0 {
		done("veri birimleri korundu: %s", strings.Join(kept, ", "))
	}
	return nil
}
