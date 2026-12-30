package main

// Bağlanan klasöre uygulamanın kullanıcısı yazabiliyor mu; onay varsa ACL ile izin verilir.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// hasSSH: klasörün kendisinde ya da bir alt klasöründe .ssh var mı (/home gibi)
func hasSSH(dir string) bool {
	if exists(filepath.Join(dir, ".ssh")) {
		return true
	}
	entries, _ := os.ReadDir(dir)
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return e.IsDir() && exists(filepath.Join(dir, e.Name(), ".ssh"))
	})
}

// processUsers: /proc/*/status satırlarından root olmayan "uid:gid" çiftleri
func processUsers(status string) (l []string) {
	uid := ""
	for _, line := range strings.Split(status, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		switch f[0] {
		case "Uid:":
			uid = f[2] // etkin kimlik
		case "Gid:":
			if u := uid + ":" + f[2]; uid != "" && uid != "0" && !slices.Contains(l, u) {
				l = append(l, u)
			}
		}
	}
	return l
}

// canWrite: konteyner içinde o kullanıcıyla deneme dosyası oluşturup siler (ACL de hesaba katılır)
func canWrite(name, user, target string) bool {
	return exec.Command("podman", "exec", "--user", user, name, "sh", "-c",
		`f="$1/.kutu-yazma-$$"; : > "$f" && rm -f "$f"`, "sh", target).Run() == nil
}

func checkWrite(name string, folders []string, grant bool) {
	out, _ := exec.Command("podman", "exec", name, "sh", "-c", "cat /proc/[0-9]*/status 2>/dev/null").Output()
	users := processUsers(string(out))
	for _, f := range folders {
		host, target, write, err := splitFolder(f)
		if err != nil || !write {
			continue
		}
		for _, u := range users {
			if canWrite(name, u, target) {
				continue
			}
			if !grant {
				fmt.Printf("  ! %s: uygulama kullanıcısı (%s) yazamıyor. \"Yazma izni ver\" kutusuyla yeniden uygula\n", host, u)
				continue
			}
			uid, _, _ := strings.Cut(u, ":")
			if err := grantWrite(host, uid); err != nil {
				fmt.Printf("  ! %s: izin verilemedi: %v\n", host, err)
			} else if canWrite(name, u, target) {
				done("%s: %s için yazma izni verildi", host, u)
			} else {
				fmt.Printf("  ! %s: ACL verildi ama üst klasöre yazılamıyor (alt klasörlere yazılabilir)\n", host)
			}
		}
	}
}

// grantWrite: gizli dosyalar ve sembolik bağlar dışarıda kalır; .ssh barındıran klasörün
// kendisine yalnızca okuma verilir (yazma izni .ssh'ı yeniden adlandırmaya yeterdi)
func grantWrite(host, uid string) error {
	if _, err := strconv.Atoi(uid); err != nil {
		return err
	}
	info, err := os.Stat(host)
	if err != nil {
		return err
	}
	users := []string{uid}
	if s, ok := info.Sys().(*syscall.Stat_t); ok && s.Uid != 0 {
		users = append(users, strconv.Itoa(int(s.Uid))) // sahibi de yüklenenleri düzenleyebilsin
	}
	entries, err := os.ReadDir(host)
	if err != nil {
		return err
	}
	for _, u := range users {
		top := []string{"-m", "u:" + u + ":rwX,d:u:" + u + ":rwX", host}
		if hasSSH(host) {
			top = []string{"-m", "u:" + u + ":rX", host}
		}
		errs := []error{setfacl(top...)}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") || e.Type()&os.ModeSymlink != 0 {
				continue
			}
			if path := filepath.Join(host, e.Name()); e.IsDir() && exists(filepath.Join(path, ".ssh")) {
				errs = append(errs, grantWrite(path, uid)) // ev klasörü: gizliler yine dışarıda
				continue
			}
			acl := "u:" + u + ":rwX"
			if e.IsDir() {
				acl += ",d:u:" + u + ":rwX"
			}
			errs = append(errs, setfacl("-R", "-P", "-m", acl, filepath.Join(host, e.Name())))
		}
		if err := errors.Join(errs...); err != nil {
			return err
		}
	}
	return nil
}

func setfacl(args ...string) error {
	if out, err := exec.Command("setfacl", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("setfacl (acl paketi kurulu mu?): %w %s", err, out)
	}
	return nil
}
