package main

// Sunucu klasörü ACL izinleri. Yalnızca görünür, normal dosya ve klasörlere dokunur.
// Eklenen ACL kayıtları takip edilir; ayar kaldırılınca yalnızca Kutu'nun ekledikleri silinir.

import (
	"encoding/json"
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

var (
	aclRegistryFile = dataDir + "/klasor-acl.json"
	aclRead         = readACLCommand
	aclWrite        = writeACLCommand
)

type aclOwnerRef struct {
	Owner string `json:"owner"`
	Root  string `json:"root"`
}

type aclGrant struct {
	Path         string        `json:"path"`
	UID          string        `json:"uid"`
	AccessAdded  bool          `json:"access_added,omitempty"`
	AccessValue  string        `json:"access_value,omitempty"`
	DefaultAdded bool          `json:"default_added,omitempty"`
	DefaultValue string        `json:"default_value,omitempty"`
	Owners       []aclOwnerRef `json:"owners"`
}

type aclRegistry struct {
	Version int        `json:"version"`
	Grants  []aclGrant `json:"grants"`
}

func readACLCommand(path string) (string, error) {
	out, err := exec.Command("getfacl", "-cp", "--", path).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("getfacl: %w %s (ACL paketi kurulu mu?)", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func writeACLCommand(args ...string) error {
	// -P: işlem sırasında yol sembolik bağa dönüştürülmüşse hedefe takip etme.
	args = append([]string{"-P"}, args...)
	out, err := exec.Command("setfacl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("setfacl: %w %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func parseACL(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) != 3 && !(len(parts) == 4 && parts[0] == "default") {
			continue
		}
		out[strings.Join(parts[:len(parts)-1], ":")] = parts[len(parts)-1]
	}
	return out
}

func aclSubset(perms, mask string) bool {
	for _, p := range "rwx" {
		if strings.ContainsRune(perms, p) && !strings.ContainsRune(mask, p) {
			return false
		}
	}
	return true
}

// setfacl yeni kullanıcı girdisi eklerken maskeyi genişletebilir. Önceden maskelenmiş
// grup/kullanıcı girdileri varsa bu genişleme onlara da yetki kazandırır; bu durumda dur.
func safeMaskExpansion(entries map[string]string, prefix, uid string) bool {
	mask := entries[prefix+"mask:"]
	if mask == "" {
		mask = entries[prefix+"group:"]
	}
	if mask == "" {
		hasPrefix := false
		for key := range entries {
			if strings.HasPrefix(key, prefix) {
				hasPrefix = true
				break
			}
		}
		if !hasPrefix {
			return true // henüz varsayılan ACL yok; ilk girdi güvenle oluşturulabilir
		}
		return false
	}
	for key, perms := range entries {
		isNamedUser := strings.HasPrefix(key, prefix+"user:") && key != prefix+"user:" && key != prefix+"user:"+uid
		isGroup := strings.HasPrefix(key, prefix+"group:")
		if (isNamedUser || isGroup) && !aclSubset(perms, mask) {
			return false
		}
	}
	return true
}

func readACL(path string) (map[string]string, error) {
	b, err := aclRead(path)
	if err != nil {
		return nil, err
	}
	return parseACL(b), nil
}

func addACL(path, uid, access string, addDefault bool) (aclGrant, bool, error) {
	before, err := readACL(path)
	if err != nil {
		return aclGrant{}, false, err
	}
	accessKey, defaultKey := "user:"+uid, "default:user:"+uid
	var specs []string
	if _, exists := before[accessKey]; !exists {
		if !safeMaskExpansion(before, "", uid) {
			return aclGrant{}, false, fmt.Errorf("%s: mevcut ACL maskesi güvenle genişletilemiyor; mevcut izinleri değiştirmedim", path)
		}
		specs = append(specs, "u:"+uid+":"+access)
	}
	if addDefault {
		if _, exists := before[defaultKey]; !exists {
			if !safeMaskExpansion(before, "default:", uid) {
				return aclGrant{}, false, fmt.Errorf("%s: varsayılan ACL maskesi güvenle genişletilemiyor; mevcut izinleri değiştirmedim", path)
			}
			specs = append(specs, "d:u:"+uid+":rwX")
		}
	}
	if len(specs) == 0 {
		return aclGrant{}, false, nil // aynı UID için önceden var olan ACL değiştirilmez
	}
	cleanupNew := func() {
		var remove []string
		if _, existed := before[accessKey]; !existed {
			remove = append(remove, "u:"+uid)
		}
		if addDefault {
			if _, existed := before[defaultKey]; !existed {
				remove = append(remove, "d:u:"+uid)
			}
		}
		if len(remove) > 0 {
			_ = aclWrite("-x", strings.Join(remove, ","), "--", path)
		}
	}
	if err := aclWrite("-m", strings.Join(specs, ","), "--", path); err != nil {
		cleanupNew() // setfacl kısmi değişiklik yaptıysa yalnızca yeni girdileri temizle
		return aclGrant{}, false, err
	}
	after, err := readACL(path)
	if err != nil {
		cleanupNew()
		return aclGrant{}, false, fmt.Errorf("%s ACL değişti ancak doğrulanamadı: %w", path, err)
	}
	rec := aclGrant{Path: path, UID: uid}
	if _, existed := before[accessKey]; !existed {
		if value, ok := after[accessKey]; ok {
			rec.AccessAdded, rec.AccessValue = true, value
		}
	}
	if addDefault {
		if _, existed := before[defaultKey]; !existed {
			if value, ok := after[defaultKey]; ok {
				rec.DefaultAdded, rec.DefaultValue = true, value
			}
		}
	}
	if (!rec.AccessAdded && !rec.DefaultAdded) ||
		(!rec.AccessAdded && len(specs) > 0 && strings.Contains(strings.Join(specs, ","), "u:"+uid+":")) ||
		(addDefault && !rec.DefaultAdded && strings.Contains(strings.Join(specs, ","), "d:u:"+uid+":")) {
		cleanupNew()
		return aclGrant{}, false, fmt.Errorf("%s: setfacl çalıştı ancak eklenen ACL doğrulanamadı", path)
	}
	return rec, true, nil
}

// Yalnızca Kutu'nun eklediği ve değeri sonradan değiştirilmemiş girdileri siler.
// setfacl maskeyi kalan girdilere göre yeniden hesaplar.
func removeACLGrant(rec aclGrant) error {
	current, err := readACL(rec.Path)
	if err != nil {
		return err
	}
	var errs []error
	if rec.AccessAdded && current["user:"+rec.UID] == rec.AccessValue {
		if err := aclWrite("-x", "u:"+rec.UID, "--", rec.Path); err != nil {
			errs = append(errs, err)
		}
	}
	current, readErr := readACL(rec.Path)
	if readErr != nil {
		errs = append(errs, readErr)
	} else if rec.DefaultAdded && current["default:user:"+rec.UID] == rec.DefaultValue {
		if err := aclWrite("-x", "d:u:"+rec.UID, "--", rec.Path); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func loadACLRegistry() (aclRegistry, error) {
	var state aclRegistry
	b, err := os.ReadFile(aclRegistryFile)
	if os.IsNotExist(err) {
		return aclRegistry{Version: 1}, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(b, &state); err != nil {
		return state, fmt.Errorf("klasör ACL kayıt dosyası okunamadı: %w", err)
	}
	if state.Version != 1 {
		return state, fmt.Errorf("desteklenmeyen klasör ACL kayıt sürümü: %d", state.Version)
	}
	return state, nil
}

func saveACLRegistry(state aclRegistry) error {
	if err := os.MkdirAll(filepath.Dir(aclRegistryFile), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(aclRegistryFile), ".klasor-acl-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, aclRegistryFile)
}

func grantIndex(state aclRegistry, path, uid string) int {
	return slices.IndexFunc(state.Grants, func(g aclGrant) bool { return g.Path == path && g.UID == uid })
}

func hasACLRef(g aclGrant, owner, root string) bool {
	return slices.ContainsFunc(g.Owners, func(o aclOwnerRef) bool { return o.Owner == owner && o.Root == root })
}

func grantPath(state *aclRegistry, path, uid, access, owner, root string, dir, addDefault bool) (bool, error) {
	i := grantIndex(*state, path, uid)
	if i >= 0 {
		g := &state.Grants[i]
		current, err := readACL(path)
		if err != nil {
			return false, err
		}
		// Yalnızca Kutu'nun eklediği ACL hâlâ beklenen değerdeyse sıkılaştır.
		if !strings.ContainsRune(access, 'w') && g.AccessAdded &&
			current["user:"+uid] == g.AccessValue && strings.ContainsRune(g.AccessValue, 'w') {
			oldValue := g.AccessValue
			if err := aclWrite("-m", "u:"+uid+":"+access, "--", path); err != nil {
				return false, err
			}
			after, err := readACL(path)
			if err != nil || after["user:"+uid] == oldValue {
				_ = aclWrite("-m", "u:"+uid+":"+oldValue, "--", path)
				if err != nil {
					return false, err
				}
				return false, fmt.Errorf("%s: ACL sıkılaştırması doğrulanamadı", path)
			}
			g.AccessValue = after["user:"+uid]
			if err := saveACLRegistry(*state); err != nil {
				g.AccessValue = oldValue
				_ = aclWrite("-m", "u:"+uid+":"+oldValue, "--", path)
				return false, err
			}
		}
		if hasACLRef(*g, owner, root) {
			return false, nil
		}
		g.Owners = append(g.Owners, aclOwnerRef{Owner: owner, Root: root})
		if err := saveACLRegistry(*state); err != nil {
			g.Owners = slices.DeleteFunc(g.Owners, func(o aclOwnerRef) bool { return o.Owner == owner && o.Root == root })
			return false, err
		}
		return true, nil
	}
	rec, changed, err := addACL(path, uid, access, dir && addDefault)
	if err != nil || !changed {
		return false, err
	}
	rec.Owners = []aclOwnerRef{{Owner: owner, Root: root}}
	state.Grants = append(state.Grants, rec)
	if err := saveACLRegistry(*state); err != nil {
		_ = removeACLGrant(rec)
		state.Grants = state.Grants[:len(state.Grants)-1]
		return false, err
	}
	return true, nil
}

func removeACLRef(state *aclRegistry, path, uid, owner, root string) {
	i := grantIndex(*state, path, uid)
	if i < 0 {
		return
	}
	g := &state.Grants[i]
	g.Owners = slices.DeleteFunc(g.Owners, func(o aclOwnerRef) bool { return o.Owner == owner && o.Root == root })
}

func rollbackGrant(state *aclRegistry, owner, root string, touched []string) error {
	var errs []error
	for _, key := range touched {
		path, uid, _ := strings.Cut(key, "\x00")
		removeACLRef(state, path, uid, owner, root)
	}
	kept := state.Grants[:0]
	for _, g := range state.Grants {
		if len(g.Owners) == 0 {
			if err := removeACLGrant(g); err != nil {
				errs = append(errs, err)
				kept = append(kept, g)
			}
		} else {
			kept = append(kept, g)
		}
	}
	state.Grants = kept
	if err := saveACLRegistry(*state); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func insideSSH(path string) bool {
	path = filepath.Clean(path)
	for p := path; ; p = filepath.Dir(p) {
		if filepath.Base(p) == ".ssh" {
			return true
		}
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
	}
	return false
}

func grantTree(host, uid, owner string) error {
	if insideSSH(host) {
		return fmt.Errorf("%s .ssh dizininin içinde; RW bağlantı için izin verilmiyor", host)
	}
	state, err := loadACLRegistry()
	if err != nil {
		return err
	}
	// Gizli girdilerin, sembolik bağların ve özel dosyaların üst dizinlerini koru.
	protected := map[string]bool{}
	err = filepath.WalkDir(host, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == host {
			return nil
		}
		excluded := strings.HasPrefix(entry.Name(), ".") || entry.Type()&os.ModeSymlink != 0 ||
			(!entry.IsDir() && !entry.Type().IsRegular())
		if !excluded {
			return nil
		}
		for parent := filepath.Dir(path); within(parent, host); parent = filepath.Dir(parent) {
			protected[parent] = true
			if parent == host {
				break
			}
		}
		if entry.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("klasör içeriği güvenle taranamadı: %w", err)
	}

	var touched []string
	rollback := func(cause error) error {
		return errors.Join(cause, rollbackGrant(&state, owner, host, touched))
	}
	walkErr := filepath.WalkDir(host, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path != host && (strings.HasPrefix(entry.Name(), ".") || entry.Type()&os.ModeSymlink != 0 ||
			(!entry.IsDir() && !entry.Type().IsRegular())) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dir := entry.IsDir()
		access, defaults := "rwX", dir && !protected[path]
		if dir && protected[path] {
			access = "rX" // içindeki gizli/özel girdi yeniden adlandırılamasın veya silinmesin
		}
		changed, err := grantPath(&state, path, uid, access, owner, host, dir, defaults)
		if err != nil {
			return err
		}
		if changed {
			touched = append(touched, path+"\x00"+uid)
		}
		return nil
	})
	if walkErr != nil {
		return rollback(walkErr)
	}
	return nil
}

func grantWrite(host, uid, owner string) error {
	if _, err := strconv.Atoi(uid); err != nil {
		return err
	}
	if insideSSH(host) {
		return fmt.Errorf("%s .ssh dizininin içinde; RW bağlantı için izin verilmiyor", host)
	}
	info, err := os.Stat(host)
	if err != nil {
		return err
	}
	users := []string{uid}
	if s, ok := info.Sys().(*syscall.Stat_t); ok && s.Uid != 0 {
		hostUID := strconv.Itoa(int(s.Uid))
		if !slices.Contains(users, hostUID) {
			users = append(users, hostUID)
		}
	}
	for _, u := range users {
		if err := grantTree(host, u, owner); err != nil {
			return err
		}
	}
	return nil
}

// hasSSH .ssh klasörünü tüm derinliklerde, gizli dizinlerin içinde de arar.
// Okuma hatasında güvenli tarafta kalıp risk var kabul eder. Sembolik bağları izlemez.
func hasSSH(dir string) bool {
	if insideSSH(dir) {
		return true
	}
	found := false
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path != dir && entry.Name() == ".ssh" {
			found = true
			return fs.SkipAll
		}
		return nil
	})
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
			uid = f[2]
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

func checkWrite(app, svc, name string, folders []string, grant bool) {
	out, _ := exec.Command("podman", "exec", name, "sh", "-c", "cat /proc/[0-9]*/status 2>/dev/null").Output()
	users := processUsers(string(out))
	owner := app + "::" + svc
	for _, f := range folders {
		host, target, write, err := splitFolder(f)
		if err != nil || !write {
			continue
		}
		for _, u := range users {
			uid, _, _ := strings.Cut(u, ":")
			if grant {
				// Her ayar uygulamasında yeniden tara: sonradan eklenen gizli yollar
				// üst dizinlerdeki daha önce verilmiş yazma ACL'sini sıkılaştırabilsin.
				if err := grantWrite(host, uid, owner); err != nil {
					fmt.Printf("  ! %s: izin verilemedi: %v\n", host, err)
					continue
				}
			}
			if canWrite(name, u, target) {
				continue
			}
			if !grant {
				fmt.Printf("  ! %s: uygulama kullanıcısı (%s) yazamıyor. \"Yazma izni ver\" kutusuyla yeniden uygula\n", host, u)
				continue
			}
			fmt.Printf("  ! %s: bağlama kökünde yazma denemesi başarısız; korumalı üst klasör veya mevcut ACL yazmayı engelliyor\n", host)
		}
	}
}
func writableFolderRoots(folders []string) []string {
	var roots []string
	for _, f := range folders {
		host, _, write, err := splitFolder(f)
		if err == nil && write && !slices.Contains(roots, host) {
			roots = append(roots, host)
		}
	}
	return roots
}

// RW bağlantısı kaldırılınca owner referansı düşürülür. Aynı ACL başka servisçe
// kullanılıyorsa son referans da kalkana kadar izin korunur.
func revokeStaleACL(owner string, activeRoots []string) error {
	state, err := loadACLRegistry()
	if err != nil {
		return err
	}
	active := map[string]bool{}
	for _, root := range activeRoots {
		active[root] = true
	}
	kept := make([]aclGrant, 0, len(state.Grants))
	var errs []error
	for _, g := range state.Grants {
		owners := g.Owners[:0]
		for _, ref := range g.Owners {
			if ref.Owner == owner && !active[ref.Root] {
				continue
			}
			owners = append(owners, ref)
		}
		g.Owners = owners
		if len(g.Owners) == 0 {
			if err := removeACLGrant(g); err != nil {
				errs = append(errs, fmt.Errorf("%s (UID %s): %w", g.Path, g.UID, err))
				kept = append(kept, g) // başarısız geri alma kaydı kaybolmasın
			}
			continue
		}
		kept = append(kept, g)
	}
	state.Grants = kept
	if err := saveACLRegistry(state); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
