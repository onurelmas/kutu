package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var activeFakeACL *fakeACLStore

type fakeACLStore struct {
	entries  map[string]map[string]string
	failPath string
}

func newFakeACL(t *testing.T) *fakeACLStore {
	t.Helper()
	store := &fakeACLStore{entries: map[string]map[string]string{}}
	activeFakeACL = store
	oldRead, oldWrite, oldFile := aclRead, aclWrite, aclRegistryFile
	aclRead = store.read
	aclWrite = store.write
	aclRegistryFile = filepath.Join(t.TempDir(), "klasor-acl.json")
	t.Cleanup(func() {
		aclRead, aclWrite, aclRegistryFile = oldRead, oldWrite, oldFile
		activeFakeACL = nil
	})
	return store
}

func baseFakeACL() map[string]string {
	return map[string]string{"user:": "rwx", "group:": "r-x", "other:": "r-x"}
}

func cloneACL(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (f *fakeACLStore) get(path string) map[string]string {
	if m, ok := f.entries[path]; ok {
		return cloneACL(m)
	}
	return baseFakeACL()
}

func (f *fakeACLStore) read(path string) (string, error) {
	m := f.get(path)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&out, "%s:%s\n", k, m[k])
	}
	return out.String(), nil
}

func fakePerms(perms string) string {
	perms = strings.ReplaceAll(perms, "X", "x")
	var out strings.Builder
	for _, want := range "rwx" {
		if strings.ContainsRune(perms, want) {
			out.WriteRune(want)
		} else {
			out.WriteRune('-')
		}
	}
	return out.String()
}

func fakePerms(perms string) string {
	perms = strings.ReplaceAll(perms, "X", "x")
	var out strings.Builder
	for _, want := range "rwx" {
		if strings.ContainsRune(perms, want) {
			out.WriteRune(want)
		} else {
			out.WriteRune('-')
		}
	}
	return out.String()
}

func fakeSpec(spec string) (key, perms string, err error) {
	prefix := ""
	if strings.HasPrefix(spec, "d:") {
		prefix, spec = "default:", strings.TrimPrefix(spec, "d:")
	}
	p := strings.Split(spec, ":")
	if len(p) < 2 {
		return "", "", errors.New("bad ACL spec")
	}
	switch p[0] {
	case "u":
		if len(p) == 2 {
			return prefix + "user:" + p[1], "", nil
		}
		if len(p) == 3 {
			return prefix + "user:" + p[1], fakePerms(p[2]), nil
		}
	case "g":
		if len(p) == 2 {
			return prefix + "group:" + p[1], "", nil
		}
		if len(p) == 3 {
			return prefix + "group:" + p[1], fakePerms(p[2]), nil
		}
	}
	return "", "", errors.New("bad ACL spec")
}

func fakeMask(m map[string]string, prefix string) {
	union := map[rune]bool{}
	named := false
	for key, perms := range m {
		isNamedUser := strings.HasPrefix(key, prefix+"user:") && key != prefix+"user:"
		isGroup := strings.HasPrefix(key, prefix+"group:")
		if isNamedUser || (isGroup && key != prefix+"group:") {
			named = true
		}
		if isNamedUser || isGroup {
			for _, p := range "rwx" {
				if strings.ContainsRune(perms, p) {
					union[p] = true
				}
			}
		}
	}
	maskKey := prefix + "mask:"
	if !named {
		delete(m, maskKey)
		return
	}
	var perms strings.Builder
	for _, p := range "rwx" {
		if union[p] {
			perms.WriteRune(p)
		} else {
			perms.WriteRune('-')
		}
	}
	m[maskKey] = perms.String()
}

func (f *fakeACLStore) write(args ...string) error {
	if len(args) < 3 {
		return errors.New("bad setfacl args")
	}
	op, spec, path := args[0], args[1], args[len(args)-1]
	if op == "-m" && path == f.failPath {
		return errors.New("injected setfacl failure")
	}
	m := f.get(path)
	specs := strings.Split(spec, ",")
	if op == "-m" {
		for _, item := range specs {
			key, perms, err := fakeSpec(item)
			if err != nil {
				return err
			}
			if strings.HasPrefix(key, "default:") {
				for _, pair := range [][2]string{{"default:user:", "rwx"}, {"default:group:", "r-x"}, {"default:other:", "r-x"}} {
					if _, ok := m[pair[0]]; !ok {
						m[pair[0]] = pair[1]
					}
				}
			}
			m[key] = perms
		}
		fakeMask(m, "")
		fakeMask(m, "default:")
	} else if op == "-x" {
		for _, item := range specs {
			key, _, err := fakeSpec(item)
			if err != nil {
				return err
			}
			delete(m, key)
		}
		fakeMask(m, "")
		fakeMask(m, "default:")
	} else {
		return errors.New("unknown setfacl operation")
	}
	f.entries[path] = m
	return nil
}

func TestProcessUsers(t *testing.T) {
	in := "Uid:\t0\t0\t0\t0\nGid:\t0\t0\t0\t0\nUid:\t101\t101\t101\t101\nGid:\t101\t101\t101\t101\nUid:\t101\t101\t101\t101\nGid:\t101\t101\t101\t101\n"
	if got := processUsers(in); !slices.Equal(got, []string{"101:101"}) {
		t.Fatal(got)
	}
}

func TestHasSSHFindsArbitraryDepthAndHiddenParents(t *testing.T) {
	root := t.TempDir()
	ssh := filepath.Join(root, ".cache", "ekip", "kullanici", ".ssh")
	if err := os.MkdirAll(ssh, 0700); err != nil {
		t.Fatal(err)
	}
	if !hasSSH(root) || !hasSSH(ssh) {
		t.Fatal("derindeki veya seçilen .ssh dizini bulunamadı")
	}
}

func TestGrantTreeSkipsHiddenAndSymlinkEntries(t *testing.T) {
	fake := newFakeACL(t)
	root := t.TempDir()
	visible := filepath.Join(root, "visible")
	if err := os.Mkdir(visible, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(visible, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(visible, ".git", "config"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(visible, ".env"), []byte("SECRET=x"), 0600); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(visible, "not-hidden.txt")
	if err := os.WriteFile(plain, []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(target, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	uid := strconv.Itoa(os.Getuid())
	if err := grantWrite(root, uid, "site::web"); err != nil {
		t.Fatal(err)
	}
	rootACL, _ := readACL(root)
	visibleACL, _ := readACL(visible)
	fileACL, _ := readACL(plain)
	if !aclHasExpected(rootACL["user:"+uid], "r-x") || !aclHasExpected(visibleACL["user:"+uid], "r-x") {
		t.Fatalf("gizli girdilerin üst dizinleri yazılabilir olmamalı: root=%v visible=%v", rootACL, visibleACL)
	}
	if !strings.Contains(fileACL["user:"+uid], "w") {
		t.Fatalf("görünür dosyaya yazma izni verilmedi: %v", fileACL)
	}
	for _, excluded := range []string{filepath.Join(root, ".env"), filepath.Join(visible, ".git"), filepath.Join(visible, ".env"), link, target} {
		if _, ok := fake.entries[excluded]; ok {
			t.Errorf("hariç tutulan yola ACL uygulandı: %s", excluded)
		}
	}
}

func TestGrantTreeProtectsAncestorsOfDeepSSH(t *testing.T) {
	newFakeACL(t)
	root := t.TempDir()
	one := filepath.Join(root, "one")
	two := filepath.Join(one, "two")
	ssh := filepath.Join(two, ".ssh")
	if err := os.MkdirAll(ssh, 0700); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(two, "readme.txt")
	if err := os.WriteFile(plain, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	uid := strconv.Itoa(os.Getuid())
	if err := grantWrite(root, uid, "site::web"); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{root, one, two} {
		acl, _ := readACL(dir)
		if !aclHasExpected(acl["user:"+uid], "r-x") || strings.Contains(acl["user:"+uid], "w") {
			t.Errorf(".ssh üst dizini yazılabilir olmamalı (%s): %v", dir, acl)
		}
		if _, ok := acl["default:user:"+uid]; ok {
			t.Errorf(".ssh üst dizininde yazılabilir varsayılan ACL olmamalı: %s", dir)
		}
	}
	if _, ok := fake.entries[ssh]; ok {
		t.Fatal(".ssh klasörüne ACL uygulanmamalı")
	}
	fileACL, _ := readACL(plain)
	if !strings.Contains(fileACL["user:"+uid], "w") {
		t.Fatalf("görünür dosya yazılabilir olmalı: %v", fileACL)
	}
}

func aclHasExpected(got, want string) bool {
	return got == want
}

func TestGrantTreeTightensExistingKutuACLWhenHiddenPathAppears(t *testing.T) {
	newFakeACL(t)
	root := t.TempDir()
	uid := strconv.Itoa(os.Getuid())
	if err := grantWrite(root, uid, "site::web"); err != nil {
		t.Fatal(err)
	}
	before, _ := readACL(root)
	if !strings.Contains(before["user:"+uid], "w") {
		t.Fatalf("ilk izin yazılabilir olmalı: %v", before)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := grantWrite(root, uid, "site::web"); err != nil {
		t.Fatal(err)
	}
	after, _ := readACL(root)
	if strings.Contains(after["user:"+uid], "w") {
		t.Fatalf("sonradan eklenen gizli dosyanın üst dizini yazılabilir kaldı: %v", after)
	}
}

func TestGrantTreeTightensExistingKutuACLWhenHiddenPathAppears(t *testing.T) {
	newFakeACL(t)
	root := t.TempDir()
	uid := strconv.Itoa(os.Getuid())
	if err := grantWrite(root, uid, "site::web"); err != nil {
		t.Fatal(err)
	}
	before, _ := readACL(root)
	if !strings.Contains(before["user:"+uid], "w") {
		t.Fatalf("ilk izin yazılabilir olmalı: %v", before)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := grantWrite(root, uid, "site::web"); err != nil {
		t.Fatal(err)
	}
	after, _ := readACL(root)
	if strings.Contains(after["user:"+uid], "w") {
		t.Fatalf("sonradan eklenen gizli dosyanın üst dizini yazılabilir kaldı: %v", after)
	}
}

func TestACLReferencesAreSharedAndRevokedOnLastRemoval(t *testing.T) {
	fake := newFakeACL(t)
	root := t.TempDir()
	file := filepath.Join(root, "data.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	uid := strconv.Itoa(os.Getuid())
	if err := grantWrite(root, uid, "app-a::web"); err != nil {
		t.Fatal(err)
	}
	if err := grantWrite(root, uid, "app-b::web"); err != nil {
		t.Fatal(err)
	}
	state, err := loadACLRegistry()
	if err != nil || len(state.Grants) != 2 {
		t.Fatalf("ACL kayıtları eksik: %+v, %v", state, err)
	}
	for _, g := range state.Grants {
		if len(g.Owners) != 2 {
			t.Fatalf("paylaşılan klasörün iki sahibi olmalı: %+v", g)
		}
	}
	if err := revokeStaleACL("app-a::web", nil); err != nil {
		t.Fatal(err)
	}
	stillThere, _ := readACL(root)
	if _, ok := stillThere["user:"+uid]; !ok {
		t.Fatal("ilk servis kaldırılınca diğer servisin ACL izni silindi")
	}
	if err := revokeStaleACL("app-b::web", nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, file} {
		acl, _ := readACL(path)
		if _, ok := acl["user:"+uid]; ok {
			t.Errorf("son referans kaldırılınca Kutu ACL'si kaldı: %s: %v", path, acl)
		}
	}
	state, err = loadACLRegistry()
	if err != nil || len(state.Grants) != 0 {
		t.Fatalf("geri alınan ACL kayıtları temizlenmedi: %+v, %v", state, err)
	}
	if fake.entries[root]["group:"] != "r-x" {
		t.Fatalf("önceden var olan grup izni değişti: %v", fake.entries[root])
	}
}

func TestPreExistingUserACLIsNeverOverwrittenOrRemoved(t *testing.T) {
	newFakeACL(t)
	root := t.TempDir()
	file := filepath.Join(root, "preexisting.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	uid := strconv.Itoa(os.Getuid())
	pre := baseFakeACL()
	pre["mask:"] = "r-x"
	pre["user:"+uid] = "r-x"
	store := activeFakeACL
	if store == nil {
		t.Fatal("sahte ACL deposu kurulamadı")
	}
	store.entries[file] = pre
	if err := grantWrite(root, uid, "app::web"); err != nil {
		t.Fatal(err)
	}
	got, _ := readACL(file)
	if got["user:"+uid] != "r-x" {
		t.Fatalf("önceden var olan kullanıcı ACL'si değiştirildi: %v", got)
	}
	if err := revokeStaleACL("app::web", nil); err != nil {
		t.Fatal(err)
	}
	got, _ = readACL(file)
	if got["user:"+uid] != "r-x" {
		t.Fatalf("Kutu önceden var olan ACL'yi sildi: %v", got)
	}
}

func TestGrantRollsBackEarlierACLsWhenLaterPathFails(t *testing.T) {
	fake := newFakeACL(t)
	root := t.TempDir()
	file := filepath.Join(root, "will-fail.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	fake.failPath = file
	uid := strconv.Itoa(os.Getuid())
	if err := grantWrite(root, uid, "app::web"); err == nil {
		t.Fatal("setfacl hatası bekleniyordu")
	}
	rootACL, _ := readACL(root)
	if _, ok := rootACL["user:"+uid]; ok {
		t.Fatalf("yarım kalan ACL işlemi geri alınmadı: %v", rootACL)
	}
	state, err := loadACLRegistry()
	if err != nil || len(state.Grants) != 0 {
		t.Fatalf("başarısız işlemden ACL kaydı kaldı: %+v, %v", state, err)
	}
}

func TestUnsafeMaskExpansionIsRejectedWithoutChangingExistingACLs(t *testing.T) {
	fake := newFakeACL(t)
	root := t.TempDir()
	file := filepath.Join(root, "acl.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	pre := baseFakeACL()
	pre["mask:"] = "r-x"
	pre["user:2000"] = "rwx" // bu girdinin yazma yetkisi maskeyle kapatılmış
	fake.entries[file] = pre
	before := cloneACL(pre)
	uid := strconv.Itoa(os.Getuid())
	if err := grantWrite(root, uid, "app::web"); err == nil {
		t.Fatal("maskeyi genişletip mevcut kullanıcıya yetki vermesi engellenmeliydi")
	}
	if !slices.Equal(sortedACL(fake.entries[file]), sortedACL(before)) {
		t.Fatalf("mevcut ACL değiştirildi: got=%v want=%v", fake.entries[file], before)
	}
	rootACL, _ := readACL(root)
	if _, ok := rootACL["user:"+uid]; ok {
		t.Fatalf("başarısız işlem root ACL'sini geri almadı: %v", rootACL)
	}
}

func sortedACL(m map[string]string) []string {
	var out []string
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}
