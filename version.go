package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Sürümler: apps/<ad> yayında, .aday-<ad> onay bekliyor, .eski-<ad> önceki
func candidate(app string) string { return filepath.Join(appsDir, ".aday-"+app) }
func previous(app string) string  { return filepath.Join(appsDir, ".eski-"+app) }
func exists(p string) bool        { _, err := os.Stat(p); return err == nil }

func images(dir string, a App) []string {
	var l []string
	b, _ := os.ReadFile(filepath.Join(dir, ".imajlar.yaml"))
	if yaml.Unmarshal(b, &l) == nil && len(l) == len(a.Services) {
		return l
	}
	l = nil // 0.5 ve öncesinde yüklenenler
	for _, s := range a.Services {
		if s.Image != "" {
			l = append(l, s.Image)
		} else {
			l = append(l, "localhost/kutu/"+a.Name+"-"+s.Name)
		}
	}
	return l
}

func runArgs(a App, s Service, prefix, net, image string, trial bool, index int) []string {
	name := cname(prefix, a.Name, s.Name, index)
	args := []string{"run", "-d", "--name", name, "--network", net, "--network-alias", s.Name,
		"--log-driver", "k8s-file", "--log-opt", "max-size=10mb"}
	if s.Port > 0 && s.Count == 0 && !trial {
		p := strconv.Itoa(hostPort(s)) + ":" + strconv.Itoa(s.Port)
		if ip := bindAddr(s); ip != "" {
			p = ip + ":" + p
		}
		args = append(args, "-p", p)
	}
	args = append(args, limitArgs(s)...)
	if s.CPU > 0 {
		args = append(args, "--cpus", fmt.Sprint(s.CPU))
	}
	for j, d := range s.Data {
		if trial { // gerçek veriye dokunma: boş, geçici birim
			args = append(args, "-v", d)
		} else {
			args = append(args, "-v", fmt.Sprintf("%s-%d:%s", name, slot(s, j), d))
		}
	}
	args = append(args, folderArgs(s, trial)...)
	for k, v := range s.Env {
		if isSecret(k, v) {
			args = append(args, "--secret", name+"."+k+",type=env,target="+k)
		} else {
			args = append(args, "-e", k+"="+v)
		}
	}
	return append(args, image)
}

// link: konteyneri diğer uygulamaların ağına da bağlar (takma ad vermeden)
func link(name string, links []string) error {
	for _, l := range links {
		if err := makeNet("kutu-" + l); err != nil {
			return err
		}
		if err := podman("network", "connect", "kutu-"+l, name); err != nil {
			return fmt.Errorf("%s ağına bağlanılamadı: %w", l, err)
		}
	}
	return nil
}

// trial: yeni sürümü port açmadan çalıştırıp sınar
func trial(a App, imgs []string) error {
	net, prefix := "kutu-deneme-"+a.Name, "kutu-deneme-"
	if err := makeNet(net); err != nil {
		return err
	}
	defer func() {
		for _, s := range a.Services {
			podman("rm", "-f", "-v", "--ignore", prefix+a.Name+"-"+s.Name)
			removeSecrets(prefix+a.Name+"-"+s.Name, s)
		}
		podman("network", "rm", net)
	}()
	for i, s := range a.Services {
		if err := createSecrets(cname(prefix, a.Name, s.Name, 0), s); err != nil {
			return err
		}
		if err := podman(runArgs(a, s, prefix, net, imgs[i], true, 0)...); err != nil {
			return fmt.Errorf("%s denemede başlatılamadı: %w", s.Name, err)
		}
		if err := link(cname(prefix, a.Name, s.Name, 0), s.Links); err != nil {
			return err
		}
	}
	return verify(a, prefix)
}

// verify: konteynerler ayakta ve (tanımlıysa) sağlıklı mı
func verify(a App, prefix string) error {
	time.Sleep(10 * time.Second)
	for _, s := range a.Services {
		name := prefix + a.Name + "-" + s.Name
		inspect := func(f string) string {
			out, _ := exec.Command("podman", "inspect", "-f", f, name).Output()
			return strings.TrimSpace(string(out))
		}
		ok := inspect("{{.State.Running}}") == "true"
		if ok && s.Health != "" && s.Port > 0 {
			ip := containerIP(name)
			ok = false
			for i := 0; i < 10 && !ok; i++ {
				if ok = healthy(ip, s); !ok {
					time.Sleep(2 * time.Second)
				}
			}
		}
		if !ok {
			podman("logs", "--tail", "30", name)
			fmt.Printf("  ✗ %s kontrolden geçemedi\n", s.Name)
			return fmt.Errorf("%s kontrolden geçemedi", s.Name)
		}
		if s.Health != "" && s.Port > 0 {
			done("%s sağlık kontrolünden geçti", s.Name)
		} else {
			done("%s çalışıyor (sağlık kontrolü yapılmadı)", s.Name)
		}
	}
	return nil
}

func start(dir string) error {
	a, err := load(dir)
	if err != nil {
		return err
	}
	net := "kutu-" + a.Name
	if err := makeNet(net); err != nil {
		return err
	}
	imgs := images(dir, a)
	for i, s := range a.Services {
		for n := 0; n < max(s.Count, 1); n++ {
			if err := createSecrets(cname("kutu-", a.Name, s.Name, n), s); err != nil {
				return err
			}
			if err := podman(runArgs(a, s, "kutu-", net, imgs[i], false, n)...); err != nil {
				fmt.Printf("  ✗ %s başlatılamadı\n", s.Name)
				return fmt.Errorf("%s başlatılamadı: %w", s.Name, err)
			}
			if err := link(cname("kutu-", a.Name, s.Name, n), s.Links); err != nil {
				return err
			}
			done("%s başlatıldı", boxLabel(a, unit{Name: cname("kutu-", a.Name, s.Name, n), Svc: s, Index: n}))
		}
	}
	return nil
}

func remove(dir string) error {
	a, err := load(dir)
	if err != nil {
		return err
	}
	for _, u := range containers(a) {
		had := boxState(u.Name) != ""
		if err := podman("rm", "-f", "--ignore", u.Name); err != nil {
			fmt.Printf("  ✗ %s kaldırılamadı\n", boxLabel(a, u))
			return err
		}
		removeSecrets(u.Name, u.Svc)
		if had {
			done("%s konteyneri kaldırıldı", boxLabel(a, u))
		}
	}
	return nil
}

// activate: src sürümünü yayına alır, yayındaki "önceki" olur. Kilit çağırandadır.
func activate(app, src string) error {
	defer clearStep(app)
	if !exists(src) {
		return errors.New("böyle bir sürüm yok")
	}
	cur, old, tmp := filepath.Join(appsDir, app), previous(app), filepath.Join(appsDir, ".gecis-"+app)
	had := exists(cur)
	var stage string
	if had { // güncellemeden önce kod+veri yedeği; alınamazsa güncelleme yapılmaz
		var err error
		if stage, err = backup(app, "yayin-oncesi", false); err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		defer afterBackup(stage, "yayin-oncesi") // silmeden önce çalışır
		step(app, "eski sürüm kapatılıyor")
		if err := remove(cur); err != nil {
			return err
		}
	}
	keep := filepath.Join(appsDir, ".sakli-"+app) // "önceki", yeni sürüm açılana kadar durur
	// Klasörler değiştirilemezse kaldırılan konteynerler eski koddan yeniden kurulur
	abort := func(err error) error {
		if had && exists(cur) {
			return errors.Join(err, start(cur))
		}
		return err
	}
	if err := os.Rename(src, tmp); err != nil {
		return abort(err)
	}
	if had {
		os.RemoveAll(keep)
		if exists(old) { // "geri" komutunda old == src olduğundan burada yoktur
			if err := os.Rename(old, keep); err != nil {
				return abort(errors.Join(err, os.Rename(tmp, src)))
			}
		}
		if err := os.Rename(cur, old); err != nil {
			return abort(errors.Join(err, os.Rename(tmp, src)))
		}
	}
	if err := os.Rename(tmp, cur); err != nil {
		if had {
			err = errors.Join(err, os.Rename(old, cur), os.Rename(tmp, src))
		}
		return abort(err)
	}
	os.Remove(stopMark(app))
	step(app, "yeni sürüm başlatılıyor")
	err := start(cur)
	if err == nil && had {
		var a App
		if a, err = load(cur); err == nil {
			step(app, "sağlık kontrolü yapılıyor, birkaç saniye sürer")
			err = verify(a, "kutu-")
		}
	}
	if err != nil && had { // açılmadı: eskisine dön, hatalı olan aday kalır
		step(app, "yeni sürüm açılmadı – eski sürüme dönülüyor")
		remove(cur)
		if e := revertDirs(cur, old, src, tmp, keep); e != nil {
			return errors.Join(err, fmt.Errorf("eski sürüm klasörü geri alınamadı: %w", e))
		}
		a, e := load(cur)
		if e == nil {
			e = restoreData(a, a.Name, stage)
		}
		if e != nil {
			return errors.Join(err, fmt.Errorf("veri geri yüklenemedi, 'yayin-oncesi' yedeğini kullan: %w", e))
		}
		if e := start(cur); e != nil {
			return errors.Join(err, e)
		}
		return fmt.Errorf("yeni sürüm açılmadı, eskisine dönüldü: %w", err)
	}
	if err == nil {
		if a, e := load(cur); e == nil {
			if aclErr := reconcileAppACL(a); aclErr != nil {
				err = fmt.Errorf("yeni sürüm yayımlandı ancak eski klasör ACL izinleri tamamen geri alınamadı: %w", aclErr)
			}
			rememberSlots(a)
		}
	}
	if err == nil {
		os.RemoveAll(keep)
	}
	return err
}

// revertDirs: açılmayan sürümü (cur) geldiği yere (src), öncekini (old) yayına döndürür.
// "geri" komutunda src ile old aynı klasördür; bu yüzden açılmayan sürüm önce tmp'ye
// alınır ve hiçbir klasör silinmez. keep, yayından önceki "önceki" sürümdür.
func revertDirs(cur, old, src, tmp, keep string) error {
	if err := os.Rename(cur, tmp); err != nil {
		return err
	}
	if err := os.Rename(old, cur); err != nil {
		return err
	}
	if err := os.Rename(tmp, src); err != nil {
		return err
	}
	if src != old && exists(keep) {
		return os.Rename(keep, old)
	}
	return nil
}
