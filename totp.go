package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var totpFile = dataDir + "/totp"

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

var (
	totpMu   sync.Mutex
	lastStep int64 // aynı kod ikinci kez kullanılamaz
)

// totpCode: RFC 6238, 30 saniyelik adım, 6 hane
func totpCode(key []byte, step int64) string {
	m := hmac.New(sha1.New, key)
	binary.Write(m, binary.BigEndian, step)
	h := m.Sum(nil)
	o := h[len(h)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(h[o:])&0x7fffffff)%1000000)
}

// matchStep: kod tutuyorsa adımını döndürür (saat farkı için ±30 sn), yoksa 0
func matchStep(secret, code string, now time.Time) int64 {
	key, err := b32.DecodeString(strings.TrimSpace(secret))
	if err != nil || len(key) == 0 {
		return 0
	}
	code = strings.ReplaceAll(code, " ", "")
	for _, d := range []int64{0, -1, 1} {
		step := now.Unix()/30 + d
		if subtle.ConstantTimeCompare([]byte(totpCode(key, step)), []byte(code)) == 1 {
			return step
		}
	}
	return 0
}

// checkTOTP: iki adımlı giriş kapalıysa her zaman geçer
func checkTOTP(code string) bool {
	secret, err := os.ReadFile(totpFile)
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	totpMu.Lock()
	defer totpMu.Unlock()
	step := matchStep(string(secret), code, time.Now())
	if step == 0 || step <= lastStep {
		return false
	}
	lastStep = step
	return true
}

// setTOTP: yalnızca konsoldan açılır/kapatılır
func setTOTP(arg string) error {
	switch arg {
	case "kapat":
		if err := os.Remove(totpFile); err != nil && !os.IsNotExist(err) {
			return err
		}
		record("konsol", "iki adımlı giriş kapatıldı", "")
		fmt.Println("İki adımlı giriş kapatıldı.")
		return nil
	case "ac":
	default:
		return errors.New("kullanım: kutud 2fa ac|kapat")
	}
	key := make([]byte, 20)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	secret := b32.EncodeToString(key)
	uri := "otpauth://totp/Kutu?issuer=Kutu&secret=" + secret
	if _, err := exec.LookPath("qrencode"); err == nil {
		c := exec.Command("qrencode", "-t", "ANSIUTF8", uri)
		c.Stdout = os.Stdout
		c.Run()
	}
	fmt.Println("Doğrulama uygulamasına bu anahtarı ekle (zamana dayalı):", secret)
	fmt.Print("Uygulamanın gösterdiği 6 haneli kod: ")
	code, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if matchStep(secret, strings.TrimSpace(code), time.Now()) == 0 {
		return errors.New("kod tutmadı, hiçbir şey değişmedi (sunucu saatini de kontrol et)")
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(totpFile, []byte(secret), 0600); err != nil {
		return err
	}
	record("konsol", "iki adımlı giriş açıldı", "")
	fmt.Println("İki adımlı giriş açık. Açık oturumlar düştü.")
	return nil
}
