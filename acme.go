package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

// Let's Encrypt: bu dosya (e-posta adresi) varsa açıktır
const acmeFile = dataDir + "/letsencrypt"

var (
	acmeFail sync.Map // alan adı -> son hata zamanı
	manager  = &autocert.Manager{
		Prompt: autocert.AcceptTOS,
		Cache:  autocert.DirCache(dataDir + "/acme"),
		HostPolicy: func(_ context.Context, host string) error {
			poolMu.Lock()
			defer poolMu.Unlock()
			if _, ok := routes[host]; !ok || !acmeEnabled() || !publicName(host) {
				return errors.New("bu alan adı için sertifika istenmez")
			}
			return nil
		},
	}
)

func acmeEnabled() bool { return exists(acmeFile) }

func publicName(n string) bool {
	for _, s := range []string{".lan", ".local", ".localhost", ".internal", ".home.arpa", ".test"} {
		if strings.HasSuffix(n, s) {
			return false
		}
	}
	return strings.Contains(n, ".")
}

// ownCert: kullanıcının koyduğu (kendinden imzalı olmayan) sertifika önceliklidir
func ownCert(name string) bool {
	base := filepath.Join(dataDir, "sertifika", name)
	c, err := tls.LoadX509KeyPair(base+".crt", base+".key")
	if err != nil {
		return false
	}
	x, err := x509.ParseCertificate(c.Certificate[0])
	return err == nil && x.Issuer.String() != x.Subject.String()
}

func pickCert(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	name := strings.ToLower(h.ServerName)
	poolMu.Lock()
	_, known := routes[name]
	poolMu.Unlock()
	if known && acmeEnabled() && publicName(name) && !ownCert(name) {
		// Hatadan sonra 10 dk bekle (Let's Encrypt deneme sınırı)
		t, failed := acmeFail.Load(name)
		if !failed || time.Since(t.(time.Time)) > 10*time.Minute {
			c, err := manager.GetCertificate(h)
			if err == nil {
				acmeFail.Delete(name)
				return c, nil
			}
			log.Printf("Let's Encrypt (%s): %v", name, err)
			acmeFail.Store(name, time.Now())
		}
	}
	return domainCert(h)
}

func setACME(arg string) error {
	if arg == "kapat" {
		if err := os.Remove(acmeFile); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else {
		if !strings.Contains(arg, "@") {
			return errors.New("kullanım: kutud letsencrypt <e-posta|kapat>")
		}
		if err := os.MkdirAll(dataDir, 0700); err != nil {
			return err
		}
		if err := os.WriteFile(acmeFile, []byte(arg), 0600); err != nil {
			return err
		}
	}
	fmt.Println("Kaydedildi. Uygulamak için: sudo systemctl restart kutud")
	return nil
}
