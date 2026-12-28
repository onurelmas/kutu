package main

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestWordPressTemplate(t *testing.T) {
	good := wpForm{Name: "blog", Port: 8100, Title: "Deneme Sitesi", User: "yonetici", Mail: "a@ornek.com", Pass: "uzun parola 'x' $1"}
	f := good
	if err := f.complete(); err != nil {
		t.Fatal(err)
	}
	if !dbPassRe.MatchString(f.DBPass) || !dbPassRe.MatchString(f.RootPass) || f.DBPass == f.RootPass {
		t.Error("veritabanı parolaları üretilmedi")
	}
	files, err := wordpressFiles(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"web/Dockerfile", "web/apache2-kutu", "web/kur.php", "web/kutu-wp.conf"} {
		if files[n] == "" {
			t.Error("eksik dosya:", n)
		}
	}
	var a App
	if err := yaml.Unmarshal([]byte(files["kutu.yaml"]), &a); err != nil || len(a.Services) != 2 {
		t.Fatal(err, files["kutu.yaml"])
	}
	if err := missingEnv(a); err != nil {
		t.Error(err)
	}
	web := a.Services[1]
	if web.Image != "" || web.HostPort != 8100 || web.Env["KUTU_WP_ADRES"] != "http://localhost:8100" || web.Env["KUTU_WP_PASSWORD"] != good.Pass {
		t.Error(web)
	}
	// Panel parolaları gizli saymalı, kutu.yaml'da düz metin kalmasınlar
	for _, k := range []string{"KUTU_WP_PASSWORD", "WORDPRESS_DB_PASSWORD", "MARIADB_PASSWORD", "MARIADB_ROOT_PASSWORD"} {
		if !isSecret(k, "x") {
			t.Error("gizli sayılmıyor:", k)
		}
	}
	for domain, want := range map[string]string{"Ornek.com": "https://ornek.com", "blog.localhost": "http://blog.localhost"} {
		g := good
		g.Domain = domain
		if err := g.complete(); err != nil || g.address() != want {
			t.Error(domain, err, g.address())
		}
	}
	for _, bad := range []func(*wpForm){
		func(f *wpForm) { f.Pass = "kisa" },
		func(f *wpForm) { f.User = "a b" },
		func(f *wpForm) { f.Mail = "a@localhost" },
		func(f *wpForm) { f.Title = strings.Repeat("a", 101) },
		func(f *wpForm) { f.DBPass = "tirnak'li-parola" },
		func(f *wpForm) { f.Lang = "../x" },
		func(f *wpForm) { f.Domain = "a/b" },
	} {
		g := good
		bad(&g)
		if g.complete() == nil {
			t.Error("kabul edildi:", g)
		}
	}
}
