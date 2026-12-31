package main

import (
	"archive/zip"
	"embed"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Torrent şablonunun imaj dosyaları
//
//go:embed sablon/torrent
var torrentDir embed.FS

// Hazır şablonlar normal yükleme hattından geçer. İmaj sürümleri sabittir.
func templateFiles(kind, name, pass string, port int) (map[string]string, bool) {
	s := Service{Name: "db", RAM: "512m", Env: map[string]string{}}
	files := map[string]string{}
	switch kind {
	case "nginx":
		s = Service{Name: "web", Port: 80, HostPort: port, RAM: "128m", Health: "/"}
		files["Dockerfile"] = "FROM docker.io/library/nginx:1.30.9-alpine\nCOPY index.html /usr/share/nginx/html/\n"
		files["index.html"] = "<meta charset=\"utf-8\"><h1>" + name + " çalışıyor</h1>\n"
	case "torrent":
		s = Service{Name: "web", Port: 8000, HostPort: port, RAM: "512m", CPU: 1, Data: []string{"/data"}, Health: "/saglik", Stop: 30}
		for _, n := range []string{"Dockerfile", "app.py", "index.html"} {
			b, err := torrentDir.ReadFile("sablon/torrent/" + n)
			if err != nil {
				return nil, false
			}
			files[n] = string(b)
		}
	case "postgres":
		s.Image, s.Dump = "docker.io/library/postgres:17.12-alpine", "postgres"
		s.Data, s.Env["POSTGRES_PASSWORD"] = []string{"/var/lib/postgresql/data"}, pass
	case "mariadb":
		s.Image, s.Dump = "docker.io/library/mariadb:11.8", "mariadb"
		s.Data, s.Env["MARIADB_ROOT_PASSWORD"] = []string{"/var/lib/mysql"}, pass
	default:
		return nil, false
	}
	b, err := yaml.Marshal(App{Name: name, Services: []Service{s}})
	files["kutu.yaml"] = string(b)
	return files, err == nil
}

func installTemplate(w http.ResponseWriter, r *http.Request) {
	kind, name, pass := r.PostFormValue("tip"), r.PostFormValue("ad"), r.PostFormValue("parola")
	port, _ := strconv.Atoi(r.PostFormValue("port"))
	fail := func(msg string) { http.Error(w, msg, 400) }
	switch {
	case !nameRe.MatchString(name):
		fail("ad küçük harf, rakam ve tireden oluşmalı")
		return
	case exists(filepath.Join(appsDir, name)):
		fail("bu adda bir uygulama zaten var")
		return
	case (kind == "nginx" || kind == "wordpress" || kind == "torrent") && (port < 1024 || port > 65535 || usedPorts()[port]):
		fail("1024-65535 arasında boş bir port seç")
		return
	case slices.Contains([]string{"postgres", "mariadb"}, kind) && len(pass) < 12:
		fail("veritabanı parolası en az 12 karakter olmalı")
		return
	}
	var files map[string]string
	if kind == "wordpress" {
		v := r.PostFormValue
		form := wpForm{Name: name, Port: port, Domain: v("alan"), Title: v("baslik"), User: v("kullanici"),
			Mail: v("eposta"), Pass: pass, DBPass: v("dbparola"), RootPass: v("rootparola"), Lang: v("dil")}
		if err := form.complete(); err != nil {
			fail(err.Error())
			return
		}
		if oldData(name) {
			fail("bu adla silinmiş bir uygulamanın verisi duruyor; başka bir ad seçin ya da yedekten geri yükleyin")
			return
		}
		var err error
		if files, err = wordpressFiles(form); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
	} else {
		var ok bool
		if files, ok = templateFiles(kind, name, pass, port); !ok {
			fail("bilinmeyen şablon")
			return
		}
	}
	f, err := os.CreateTemp("", "kutu-*.zip")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	defer os.Remove(f.Name()) // parola içerir
	defer f.Close()
	z := zip.NewWriter(f)
	for n, body := range files {
		o, err := z.Create(n)
		if err == nil {
			_, err = o.Write([]byte(body))
		}
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
	}
	if err := z.Close(); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	run(w, "yukle", f.Name(), "sablon")
}
