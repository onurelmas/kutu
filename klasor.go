package main

// Sunucu klasörü bağlama: yalnızca panelden ayarlanır, zip belirleyemez.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Bu klasörler, içleri ve bunları kapsayan üst klasörler (/, /var ...) bağlanamaz.
var closedDirs = []string{"/etc", "/root", "/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32",
	"/boot", "/proc", "/sys", "/dev", "/run", dataDir, "/var/lib/containers", "/var/lib/docker"}

func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

func folderAllowed(host string, closed []string) bool {
	return !slices.ContainsFunc(closed, func(c string) bool { return within(host, c) || within(c, host) })
}

func closedFolders() []string {
	l := slices.Clone(closedDirs)
	// dış yedek klasörü de kapalı: uygulama kendi yedeğini silememeli
	if b, err := os.ReadFile(offsiteFile); err == nil {
		if p := strings.TrimSpace(string(b)); filepath.IsAbs(p) {
			l = append(l, filepath.Clean(p))
		}
	}
	return l
}

// splitFolder: "sunucu:konteyner" ya da "sunucu:konteyner:rw"
func splitFolder(f string) (host, target string, write bool, err error) {
	p := strings.Split(strings.TrimSpace(f), ":")
	if len(p) == 3 && (p[2] == "rw" || p[2] == "ro") {
		write, p = p[2] == "rw", p[:2]
	}
	if len(p) != 2 || !filepath.IsAbs(p[0]) || !filepath.IsAbs(p[1]) || strings.Contains(f, ",") {
		return "", "", false, fmt.Errorf("geçersiz klasör satırı: %q (örnek: /srv/dosyalar:/dosyalar:rw)", f)
	}
	return filepath.Clean(p[0]), filepath.Clean(p[1]), write, nil
}

// parseFolders: sembolik bağlar çözülür; kaydedilen yol gerçek yoldur.
func parseFolders(text string, data, closed []string) ([]string, error) {
	var l, targets []string
	for _, f := range strings.Split(text, ";") {
		if strings.TrimSpace(f) == "" {
			continue
		}
		host, target, write, err := splitFolder(f)
		if err != nil {
			return nil, err
		}
		real, err := filepath.EvalSymlinks(host)
		if err != nil {
			return nil, fmt.Errorf("sunucuda böyle bir klasör yok: %s", host)
		}
		if i, err := os.Stat(real); err != nil || !i.IsDir() {
			return nil, fmt.Errorf("klasör değil: %s", host)
		}
		if strings.Contains(real, ":") || !folderAllowed(real, closed) {
			return nil, fmt.Errorf("%s bağlanamaz: sistem, Kutu ya da yedek klasörünü kapsıyor", real)
		}
		if target == "/" || slices.ContainsFunc(data, func(d string) bool { return within(target, d) || within(d, target) }) ||
			slices.Contains(targets, target) {
			return nil, fmt.Errorf("uygulama içindeki yol kullanılamaz (kök, veri klasörü ya da yinelenen): %s", target)
		}
		mode := "ro"
		if write {
			mode = "rw"
		}
		targets = append(targets, target)
		l = append(l, real+":"+target+":"+mode)
	}
	return l, nil
}

// folderArgs: her başlatmada yeniden denetlenir. Deneme çalıştırması salt okunurdur.
func folderArgs(s Service, trial bool) (args []string) {
	for _, f := range s.Folders {
		host, target, write, err := splitFolder(f)
		if err != nil {
			continue
		}
		if real, err := filepath.EvalSymlinks(host); err != nil || real != host || !folderAllowed(real, closedFolders()) {
			fmt.Printf("  ! %s bağlanmadı: klasör yok, değişmiş ya da artık izinli değil\n", host)
			continue
		}
		mode := "ro"
		if write && !trial {
			mode = "rw"
		}
		args = append(args, "-v", host+":"+target+":"+mode)
	}
	return args
}

// setFolders: kilit çağırandadır. Başlatılamazsa eski ayara döner.
func setFolders(app, svc, text string, grant, risky bool) error {
	if !nameRe.MatchString(app) || !nameRe.MatchString(svc) {
		return errors.New("geçersiz ad")
	}
	cur, file := filepath.Join(appsDir, app), settingFile(app)
	a, err := load(cur)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(a.Services, func(s Service) bool { return s.Name == svc })
	if i < 0 {
		return errors.New("böyle bir servis yok")
	}
	folders, err := parseFolders(text, a.Services[i].Data, closedFolders())
	if err != nil {
		return err
	}
	for _, f := range folders { // ev klasörü yazılabilir bağlanacaksa açık onay ister
		if host, _, write, _ := splitFolder(f); write && hasSSH(host) && !risky {
			return fmt.Errorf("%s içinde .ssh var: yazma izniyle bağlamak sunucuya giriş yolu açabilir. Alt klasör seç, ro kullan ya da riski onayla", host)
		}
	}
	old, oldErr := os.ReadFile(file)
	m := settings(file)
	v, had := m[svc]
	if !had {
		v.EnvOnly = true // ağ ayarları kutu.yaml'dan gelmeye devam eder
	}
	v.Folders = folders
	m[svc] = v
	b, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	step(app, "klasör ayarıyla yeniden kuruluyor")
	if err := remove(cur); err != nil {
		return err
	}
	if err = os.WriteFile(file, b, 0600); err == nil {
		err = start(cur)
	}
	if err != nil { // eski ayara dön
		remove(cur)
		if oldErr == nil {
			os.WriteFile(file, old, 0600)
		} else {
			os.Remove(file)
		}
		err = errors.Join(err, start(cur))
	} else {
		owner := app + "::" + svc
		if e := revokeStaleACL(owner, writableFolderRoots(folders)); e != nil {
			fmt.Printf("  ! eski klasör izinleri tamamen kaldırılamadı: %v\\n", e)
		}
		if !exists(stopMark(app)) {
			if current, e := load(cur); e == nil {
				for _, u := range containers(current) {
					if u.Svc.Name == svc {
						checkWrite(app, svc, u.Name, folders, grant)
					}
				}
			}
		}
	}
	if exists(stopMark(app)) {
		for _, u := range containers(a) {
			podman("stop", "--ignore", u.Name)
		}
	}
	return err
}
