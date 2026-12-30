package main

// Bağlanan klasöre uygulamanın kullanıcısı yazabiliyor mu; onay varsa ACL ile izin verilir.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// findSSH: yolun kendisinde, üstünde ya da herhangi bir derinlikte .ssh var mı.
// Gizli klasörlerin içine de bakar, sembolik bağları izlemez.
func findSSH(dir string) (bool, error) {
	if slices.Contains(strings.Split(filepath.Clean(dir), string(os.PathSeparator)), ".ssh") {
		return true, nil
	}
	found := false
	err := filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Name() == ".ssh" {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found, err
}

// hasSSH: taranamayan klasör de riskli sayılır.
func hasSSH(dir string) bool {
	found, err := findSSH(dir)
	return found || err != nil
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

// grantWrite: .ssh barındıran klasöre hiç ACL verilmez. Gizli dosya ve klasörler (her
// derinlikte), sembolik bağlar ve özel dosyalar dışarıda kalır. Verilen ACL geri alınmaz.
func grantWrite(host, uid string) error {
	if _, err := strconv.Atoi(uid); err != nil {
		return err
	}
	if found, err := findSSH(host); err != nil {
		return fmt.Errorf("klasör taranamadı: %w", err)
	} else if found {
		return errors.New(".ssh içeren klasöre Kutu yazma izni vermez; alt klasör seç ya da izinleri elle ayarla")
	}
	info, err := os.Stat(host)
	if err != nil {
		return err
	}
	users := []string{uid}
	if s, ok := info.Sys().(*syscall.Stat_t); ok && s.Uid != 0 && strconv.Itoa(int(s.Uid)) != uid {
		users = append(users, strconv.Itoa(int(s.Uid))) // sahibi de yüklenenleri düzenleyebilsin
	}
	var dirs, files []string
	err = filepath.WalkDir(host, func(path string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case path != host && strings.HasPrefix(e.Name(), "."):
			if e.IsDir() {
				return fs.SkipDir
			}
		case e.IsDir():
			dirs = append(dirs, path)
		case e.Type().IsRegular():
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, u := range users {
		acl := "u:" + u + ":rwX"
		if err := setfaclAll(acl+",d:"+acl, dirs); err != nil {
			return err
		}
		if err := setfaclAll(acl, files); err != nil {
			return err
		}
	}
	return nil
}

// setfaclAll: komut satırı sınırını aşmamak için yolları parça parça verir.
func setfaclAll(acl string, paths []string) error {
	for i := 0; i < len(paths); i += 200 {
		part := paths[i:min(i+200, len(paths))]
		if err := setfacl(append([]string{"-P", "-m", acl, "--"}, part...)...); err != nil {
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
