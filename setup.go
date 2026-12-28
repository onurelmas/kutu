package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var codeFile = dataDir + "/kurulum-kodu"

// setupCode: ilk kurulum bağlantısını yazdırır. Panel ağdan önce davranan biri
// tarafından sahiplenilemesin diye kurulum bu tek kullanımlık kodu ister.
func setupCode() error {
	if exists(passFile) {
		return errors.New("Kutu zaten kurulu. Baştan kurmak için: sudo kutud sifirla")
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(codeFile, []byte(hex.EncodeToString(b)), 0600); err != nil {
		return err
	}
	fmt.Println("Kurulumu tarayıcıda tamamla: https://localhost:8443/#kurulum/" + hex.EncodeToString(b))
	return nil
}

// reset: unutulan parola için. Uygulamalara ve yedeklere dokunmaz.
func reset() error {
	for _, f := range []string{passFile, totpFile, recoveryFile, netFile, hostFile, offsiteFile} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	record("konsol", "ayarlar sıfırlandı", "")
	return setupCode()
}

func savePassword(p string) error {
	if len(p) < 8 || len(p) > 72 {
		return errors.New("parola 8-72 karakter olmalı")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return os.WriteFile(passFile, h, 0600)
}

func saveTOTP(secret, code string) error {
	if k, err := b32.DecodeString(secret); err != nil || len(k) < 16 {
		return errors.New("geçersiz anahtar")
	}
	if matchStep(secret, code, time.Now()) == 0 {
		// Kod başka bir saate aitse sorun kayıtta değil saattedir
		for d := -40; d <= 40; d++ {
			if matchStep(secret, code, time.Now().Add(time.Duration(d)*30*time.Second)) != 0 {
				if d < 0 {
					d = -d
				}
				return fmt.Errorf("sunucu ile telefonun saati yaklaşık %d saniye farklı. Bilgisayarı yeniden başlatıp saati eşitle", d*30)
			}
		}
		return errors.New("kod bu karekoda ait değil. Telefondaki eski Kutu kayıtlarını sil ve bu ekrandaki karekodu yeniden okut")
	}
	return os.WriteFile(totpFile, []byte(secret), 0600)
}

func self(stdin string, args ...string) (string, error) {
	exe, _ := os.Executable()
	c := exec.Command(exe, args...)
	c.Stdin = strings.NewReader(stdin)
	out, err := c.CombinedOutput()
	if err != nil {
		return "", errors.New(strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// local: istek bu bilgisayardan ve localhost adıyla mı geliyor. Öyleyse ilk kurulum
// kod istemez; panel ağa açılırsa uzaktan kurulum yine tek kullanımlık kod ister.
func local(r *http.Request) bool {
	ip := net.ParseIP(clientIP(r))
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	return ip != nil && ip.IsLoopback() && (host == "localhost" || host == "127.0.0.1" || host == "::1")
}

func status(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]any{"kurulu": exists(passFile), "kodGerekli": !local(r), "saat": time.Now().Unix()})
}

func setup(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !sameOrigin(r) {
		http.Error(w, "kaynak reddedildi", 403)
		return
	}
	if !reserve(ip) {
		http.Error(w, "çok fazla deneme, 5 dakika bekle", 429)
		return
	}
	setupMu.Lock()
	defer setupMu.Unlock()
	want, err := os.ReadFile(codeFile)
	code := err == nil && subtle.ConstantTimeCompare(want, []byte(r.PostFormValue("kurulum"))) == 1
	if exists(passFile) || (!local(r) && !code) {
		http.Error(w, "Kurulum yapılamıyor. Kutu zaten kurulu olabilir (sayfayı yenile) ya da kurulumu Kutu'nun çalıştığı bilgisayardan https://localhost:8443 adresinde açmalısın.", 403)
		return
	}
	pass, secret := r.PostFormValue("parola"), r.PostFormValue("anahtar")
	os.Remove(totpFile)
	if err := saveTOTP(secret, r.PostFormValue("kod")); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if err := savePassword(pass); err != nil {
		os.Remove(totpFile)
		http.Error(w, err.Error(), 400)
		return
	}
	os.Remove(codeFile)
	record(ip, "ilk kurulum", "")
	codes, err := newRecovery()
	warning := ""
	if err != nil {
		warning = "Kurtarma kodları üretilemedi, Ayarlar'dan yeniden deneyin. "
	}
	if old := r.PostFormValue("eski"); old != "" {
		if _, err := self(r.PostFormValue("eskianahtar")+"\n", "ice-aktar", old); err != nil {
			warning += "Eski yedek içe aktarılamadı (Ayarlar'dan yeniden deneyin): " + err.Error() + " "
		} else {
			warning += "Eski yedek alındı. Giriş yapınca Yedekler > Hepsini geri yükle. "
		}
	}
	if p := r.PostFormValue("hedef"); p != "" {
		if _, err := self("", "dis-hedef", p); err != nil {
			warning += "Dış yedek hedefi ayarlanamadı: " + err.Error()
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"kodlar": codes, "uyari": warning})
}

// setupTest: kurulum ekranındaki "Test et" düğmesi
func setupTest(w http.ResponseWriter, r *http.Request) {
	want, err := os.ReadFile(codeFile)
	code := err == nil && subtle.ConstantTimeCompare(want, []byte(r.PostFormValue("kurulum"))) == 1
	if !sameOrigin(r) || exists(passFile) || (!local(r) && !code) {
		http.Error(w, "izin yok", 403)
		return
	}
	var err2 error
	if key := r.PostFormValue("anahtar"); key != "" {
		err2 = testRepo(r.PostFormValue("hedef"), key)
	} else {
		_, err2 = testDir(r.PostFormValue("hedef"))
	}
	if err := err2; err != nil {
		http.Error(w, err.Error(), 400)
	}
}

func panelSettings(w http.ResponseWriter, r *http.Request) {
	target, _ := os.ReadFile(offsiteFile)
	mail, _ := os.ReadFile(acmeFile)
	json.NewEncoder(w).Encode(map[string]any{"totp": exists(totpFile), "kurtarma": len(recoveryList()), "terminal": exists(hostFile),
		"hedef": string(target), "sinir": limitMB(limitLocal), "disSinir": limitMB(limitFar), "ag": netConfig(), "parmak": fingerprint(), "adresim": clientIP(r), "saat": backupHour(), "saklama": keep(),
		"bildirim": map[string]any{"webhook": notifyConfig().Webhook != "", "sunucu": notifyConfig().Server,
			"kullanici": notifyConfig().User, "alici": notifyConfig().To}, "eposta": string(mail)})
}

// change: hassas ayarlar açık oturuma güvenmez, parola ve (açıksa) yeni kod ister
func change(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !reserve(ip) {
		http.Error(w, "çok fazla deneme, 5 dakika bekle", 429)
		return
	}
	bcryptQ <- struct{}{}
	h, err := os.ReadFile(passFile)
	if err == nil {
		err = bcrypt.CompareHashAndPassword(h, []byte(r.PostFormValue("parola")))
	}
	<-bcryptQ
	if err != nil || !checkSecond(r.PostFormValue("kod")) {
		http.Error(w, "parola veya kod hatalı (her kod bir kez kullanılır, yenisini bekle)", 403)
		return
	}
	sessMu.Lock()
	delete(attempts, ip)
	sessMu.Unlock()

	v, out := r.PostFormValue("yeni"), ""
	switch r.PostFormValue("islem") {
	case "parola":
		err = savePassword(v)
	case "2fa-ac", "kurtarma-yenile":
		if r.PostFormValue("islem") == "2fa-ac" {
			err = saveTOTP(v, r.PostFormValue("yenikod"))
		} else if !exists(totpFile) {
			err = errors.New("önce iki adımlı girişi kurun")
		}
		if err == nil {
			var codes []string
			codes, err = newRecovery()
			out = strings.Join(codes, "\n")
		}
	case "terminal-ac":
		_, err = self("", "sistem-terminali", "ac")
	case "terminal-kapat":
		_, err = self("", "sistem-terminali", "kapat")
	case "sinir":
		if err = saveLimit(limitLocal, v); err == nil {
			err = saveLimit(limitFar, r.PostFormValue("dis"))
		}
	case "bildirim-webhook":
		err = saveNotify("webhook", r.PostFormValue)
	case "bildirim-eposta":
		err = saveNotify("eposta", r.PostFormValue)
	case "plan":
		if err = savePlan(r.PostFormValue("saat"), v); err == nil {
			err = withLock(func() error {
				if err := repo(); err != nil {
					return err
				}
				return applyKeep(repoConf)
			})
		}
	case "ag":
		var restart bool
		if restart, err = saveNet(ip, r.PostFormValue); err == nil && restart {
			out = "Kaydedildi, panel yeniden başlıyor. Birkaç saniye sonra sayfayı yenile."
			go func() { time.Sleep(time.Second); os.Exit(0) }() // systemd geri açar
		}
	case "dis-hedef":
		if v == "" {
			os.Remove(offsiteConf)
			if err = os.Remove(offsiteFile); os.IsNotExist(err) {
				err = nil // zaten kapalı
			}
		} else {
			out, err = self("", "dis-hedef", v)
		}
	case "ice-aktar":
		_, err = self(r.PostFormValue("anahtar")+"\n", "ice-aktar", v)
	case "anahtar":
		if err = withLock(repo); err == nil {
			var b []byte
			b, err = os.ReadFile(repoPass)
			out = string(b)
		}
	case "letsencrypt":
		if v == "" {
			v = "kapat"
		}
		if _, err = self("", "letsencrypt", v); err == nil {
			out = "Kaydedildi, panel yeniden başlıyor."
			go func() { time.Sleep(time.Second); os.Exit(0) }() // servis yöneticisi geri açar
		}
	default:
		err = errors.New("bilinmeyen işlem")
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	fmt.Fprint(w, out)
}
