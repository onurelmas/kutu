package main

import (
	"crypto/rand"
	"embed"
	"encoding/base64"
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// WordPress şablonunun imaj dosyaları; kutu.yaml panelde girilenlerden üretilir
//
//go:embed sablon/wordpress
var wordpressDir embed.FS

var (
	wpUserRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,60}$`)
	wpMailRe = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
	wpLangRe = regexp.MustCompile(`^[a-z]{2,3}(_[A-Z]{2})?$`)
)

type wpForm struct {
	Name, Domain, Title, User, Mail, Pass, DBPass, RootPass, Lang string
	Port                                                          int
}

func randomPass() (string, error) {
	b := make([]byte, 24)
	_, err := rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b), err
}

// complete: girilenleri denetler, boş bırakılan veritabanı parolalarını üretir
func (f *wpForm) complete() error {
	f.Domain = strings.ToLower(strings.TrimSpace(f.Domain))
	f.Title, f.Mail = strings.TrimSpace(f.Title), strings.TrimSpace(f.Mail)
	if f.Lang == "" {
		f.Lang = "tr_TR"
	}
	switch {
	case f.Domain != "" && !domainRe.MatchString(f.Domain):
		return errors.New("geçersiz alan adı")
	case f.Title == "" || len([]rune(f.Title)) > 100 || strings.IndexFunc(f.Title, unicode.IsControl) >= 0:
		return errors.New("site başlığı 1-100 karakter olmalı")
	case !wpUserRe.MatchString(f.User):
		return errors.New("yönetici adı 3-60 karakter olmalı: İngilizce harf, rakam, nokta, tire, alt çizgi")
	case !wpMailRe.MatchString(f.Mail):
		return errors.New("geçerli bir e-posta adresi yazın")
	case len(f.Pass) < 12 || len(f.Pass) > 72 || strings.TrimSpace(f.Pass) != f.Pass || strings.IndexFunc(f.Pass, unicode.IsControl) >= 0:
		return errors.New("yönetici parolası 12-72 karakter olmalı, başında ve sonunda boşluk olmamalı")
	case !wpLangRe.MatchString(f.Lang):
		return errors.New("dil kodu tr_TR ya da en_US biçiminde olmalı")
	}
	for _, p := range []*string{&f.DBPass, &f.RootPass} {
		if *p == "" {
			v, err := randomPass()
			if err != nil {
				return err
			}
			*p = v
		} else if !dbPassRe.MatchString(*p) {
			return errors.New("veritabanı parolası 12-128 karakter olmalı; boşluk, tırnak, ters bölü ve Türkçe harf kullanılamaz")
		}
	}
	return nil
}

// address: WordPress'in kendini bildiği adres; sonradan KUTU_WP_ADRES ile değişir
func (f wpForm) address() string { return wpAddress(f.Domain, f.Port) }

func wpAddress(domain string, port int) string {
	switch {
	case domain == "":
		return "http://localhost:" + strconv.Itoa(port)
	case strings.HasSuffix(domain, ".localhost"):
		return "http://" + domain
	}
	return "https://" + domain
}

// movedWPAddress: alan adı ya da port panelden değişince WordPress'in yeni adresi.
// Elle yazılmış özel bir adres korunur (boş döner).
func movedWPAddress(current, oldDomain string, oldPort int, domain string, port int) string {
	current = strings.TrimRight(current, "/")
	if current != wpAddress(oldDomain, oldPort) && current != wpAddress("", oldPort) {
		return ""
	}
	if next := wpAddress(domain, port); next != current {
		return next
	}
	return ""
}

func wordpressFiles(f wpForm) (map[string]string, error) {
	a := App{Name: f.Name, Services: []Service{
		{Name: "db", Image: "docker.io/library/mariadb:11.8", RAM: "512m",
			Data: []string{"/var/lib/mysql"}, Dump: "mariadb", Env: map[string]string{
				"MARIADB_DATABASE": "wordpress", "MARIADB_USER": "wordpress",
				"MARIADB_PASSWORD": f.DBPass, "MARIADB_ROOT_PASSWORD": f.RootPass,
			}},
		{Name: "web", Dir: "web", RAM: "512m", Port: 80, HostPort: f.Port, Domain: f.Domain,
			Health: "/license.txt", Data: []string{"/var/www/html"}, Env: map[string]string{
				"WORDPRESS_DB_HOST": "db", "WORDPRESS_DB_NAME": "wordpress", "WORDPRESS_DB_USER": "wordpress",
				"WORDPRESS_DB_PASSWORD": f.DBPass,
				"KUTU_WP_ADRES":         f.address(), "KUTU_WP_BASLIK": f.Title, "KUTU_WP_DIL": f.Lang,
				"KUTU_WP_KULLANICI": f.User, "KUTU_WP_EPOSTA": f.Mail, "KUTU_WP_PASSWORD": f.Pass,
			}},
	}}
	b, err := yaml.Marshal(a)
	if err != nil {
		return nil, err
	}
	files := map[string]string{"kutu.yaml": string(b)}
	list, err := wordpressDir.ReadDir("sablon/wordpress")
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		body, err := wordpressDir.ReadFile("sablon/wordpress/" + e.Name())
		if err != nil {
			return nil, err
		}
		files["web/"+e.Name()] = string(body)
	}
	return files, nil
}

// oldData: silinmiş aynı adlı uygulamanın veri birimi duruyorsa yeni parolalar ona uymaz
func oldData(app string) bool {
	for _, svc := range []string{"db", "web"} {
		if exec.Command("podman", "volume", "exists", cname("kutu-", app, svc, 0)+"-0").Run() == nil {
			return true
		}
	}
	return false
}
