package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func testUID(t *testing.T) string {
	t.Helper()
	oldRegistry := aclRegistryFile
	aclRegistryFile = filepath.Join(t.TempDir(), "klasor-acl.json")
	t.Cleanup(func() { aclRegistryFile = oldRegistry })
	n := os.Getuid() + 30000
	if n == 0 { n = 30000 }
	return strconv.Itoa(n)
}

func openTestFD(t *testing.T, path string) int {
	t.Helper()
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { syscall.Close(fd) })
	return fd
}

func getTestACL(t *testing.T, path string) ([]byte, bool, []aclEntry) {
	t.Helper()
	fd := openTestFD(t, path)
	raw, had, err := fdGetXattr(fd, aclXattrAccess)
	if err != nil { t.Fatal(err) }
	if !had { return nil, false, nil }
	entries, err := parsePOSIXACL(raw)
	if err != nil { t.Fatal(err) }
	return raw, true, entries
}

func namedPerm(entries []aclEntry, uid string) (uint16, bool) {
	n, err := strconv.ParseUint(uid, 10, 32)
	if err != nil { return 0, false }
	i := aclUserIndex(entries, uint32(n))
	if i < 0 { return 0, false }
	return entries[i].Perm, true
}

func maskPerm(entries []aclEntry) uint16 {
	i := aclMaskIndex(entries)
	if i < 0 { return 7 }
	return entries[i].Perm
}

func entryPerm(entries []aclEntry, tag uint16, id uint32) (uint16, bool) {
	for _, e := range entries {
		if e.Tag == tag && e.ID == id { return e.Perm, true }
	}
	return 0, false
}

func TestGrantSkipsHiddenAndSymlinkAndLocksOnlyDirectParent(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	b := filepath.Join(a, "b")
	if err := os.MkdirAll(b, 0700); err != nil { t.Fatal(err) }
	hidden := filepath.Join(b, ".gitkeep")
	visible := filepath.Join(b, "visible.txt")
	if err := os.WriteFile(hidden, []byte("marker"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(visible, []byte("content"), 0600); err != nil { t.Fatal(err) }
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(b, "linked.txt")); err != nil { t.Fatal(err) }

	uid := testUID(t)
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }

	rootACL, rootHad, rootEntries := getTestACL(t, root)
	aACL, aHad, aEntries := getTestACL(t, a)
	bACL, bHad, bEntries := getTestACL(t, b)
	if !rootHad || !aHad || !bHad { t.Fatal("dizin ACL girdileri oluşturulmadı") }
	if p, ok := namedPerm(rootEntries, uid); !ok || p != 7 {
		t.Fatalf("kök dizin gereksiz yere kilitlendi: uid=%s perm=%d entries=%v", uid, p, rootEntries)
	}
	if p, ok := namedPerm(aEntries, uid); !ok || p != 7 {
		t.Fatalf("üst dizin gereksiz yere kilitlendi: uid=%s perm=%d entries=%v", uid, p, aEntries)
	}
	if p, ok := namedPerm(bEntries, uid); !ok || p != 5 {
		t.Fatalf("yalnızca gizli girdiyi doğrudan içeren dizin r-x olmalı: uid=%s perm=%d entries=%v", uid, p, bEntries)
	}
	_ = rootACL
	_ = aACL
	_ = bACL

	_, _, visibleEntries := getTestACL(t, visible)
	if p, ok := namedPerm(visibleEntries, uid); !ok || p != 6 {
		t.Fatalf("görünür dosya rw- olmalı: uid=%s perm=%d entries=%v", uid, p, visibleEntries)
	}
	_, hiddenHad, hiddenEntries := getTestACL(t, hidden)
	if !hiddenHad {
		t.Fatal("gizli dosyaya uygulama UID'si için deny ACL eklenmedi")
	}
	if p, ok := namedPerm(hiddenEntries, uid); !ok || p != 0 {
		t.Fatalf("gizli dosya uygulama UID'sine kapalı olmalı: %v", hiddenEntries)
	}
	_, _, gitEntries := getTestACL(t, filepath.Join(visible, ".git"))
	if p, ok := namedPerm(gitEntries, uid); !ok || p != 0 {
		t.Fatalf("gizli klasör uygulama UID'sine kapalı olmalı: %v", gitEntries)
	}
	_, outsideHad, _ := getTestACL(t, outside)
	if outsideHad { t.Fatal("sembolik bağın hedef dosyasına ACL eklendi") }
	_, defaultHad, err := fdGetXattr(openTestFD(t, b), "system.posix_acl_default")
	if err != nil { t.Fatal(err) }
	if defaultHad { t.Fatal("KUTU yeni default ACL oluşturmamalı") }
}

func TestDeepSSHIsFoundAndDoesNotReceiveACL(t *testing.T) {
	root := t.TempDir()
	ssh := filepath.Join(root, "a", "team", ".ssh")
	if err := os.MkdirAll(ssh, 0700); err != nil { t.Fatal(err) }
	if !hasSSH(root) || !hasSSH(ssh) { t.Fatal("derin .ssh bulunamadı") }
	uid := testUID(t)
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }
	_, had, sshEntries := getTestACL(t, ssh)
	if !had { t.Fatal(".ssh dizinine uygulama UID'si için deny ACL eklenmedi") }
	if p, ok := namedPerm(sshEntries, uid); !ok || p != 0 {
		t.Fatalf(".ssh dizini uygulama UID'sine kapalı olmalı: %v", sshEntries)
	}
	parent := filepath.Dir(ssh)
	_, parentHad, parentEntries := getTestACL(t, parent)
	if !parentHad { t.Fatal(".ssh'ın doğrudan üst dizinine koruma ACL'si uygulanmadı") }
	if p, ok := namedPerm(parentEntries, uid); !ok || p != 5 {
		t.Fatalf(".ssh üst dizini salt okunur olmalı: %v", parentEntries)
	}
}

func TestGrantReappliesToReplacementInode(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "data.txt")
	if err := os.WriteFile(file, []byte("old"), 0600); err != nil { t.Fatal(err) }
	uid := testUID(t)
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }

	replacement := filepath.Join(root, "replacement.tmp")
	if err := os.WriteFile(replacement, []byte("new"), 0600); err != nil { t.Fatal(err) }
	if err := os.Rename(replacement, file); err != nil { t.Fatal(err) }
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }

	_, had, entries := getTestACL(t, file)
	if !had { t.Fatal("yeni inode için ACL tekrar uygulanmadı") }
	if p, ok := namedPerm(entries, uid); !ok || p != 6 {
		t.Fatalf("yeni inode ACL izni hatalı: %v", entries)
	}
	state, err := readACLRegistry()
	if err != nil { t.Fatal(err) }
	var matching int
	for _, g := range state.Grants {
		if g.Path == file && g.UID == uid { matching++ }
	}
	if matching != 1 { t.Fatalf("aynı yol için tek güncel inode kaydı olmalı, got=%d", matching) }
}

func TestDeletedFileDoesNotBlockACLRevocation(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "deleted.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil { t.Fatal(err) }
	uid := testUID(t)
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }
	if err := os.Remove(file); err != nil { t.Fatal(err) }
	if err := revokeAppACL("app"); err != nil { t.Fatalf("silinmiş dosya geri almayı engellememeli: %v", err) }
	state, err := readACLRegistry()
	if err != nil { t.Fatal(err) }
	for _, g := range state.Grants {
		if g.UID == uid { t.Fatalf("silinmiş dosyanın ACL kaydı kaldı: %+v", g) }
	}
}

func TestChmodRestrictionIsNotBroadenedOnRevoke(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "private.txt")
	if err := os.WriteFile(file, []byte("secret"), 0640); err != nil { t.Fatal(err) }
	uid := testUID(t)
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }
	if err := os.Chmod(file, 0600); err != nil { t.Fatal(err) }
	if err := revokeAppACL("app"); err != nil { t.Fatal(err) }
	info, err := os.Stat(file)
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm()&0020 != 0 {
		t.Fatalf("geri alma chmod ile kısıtlanmış grup yazma iznini genişletti: %o", info.Mode().Perm())
	}
}

func TestExistingACLGroupRightsArePreserved(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "acl.txt")
	if err := os.WriteFile(file, []byte("x"), 0640); err != nil { t.Fatal(err) }
	fd := openTestFD(t, file)
	otherUID := uint32(424242)
	originalEntries := []aclEntry{
		{Tag: aclUserObj, Perm: 6, ID: aclUndefinedID},
		{Tag: aclUser, Perm: 7, ID: otherUID},
		{Tag: aclGroupObj, Perm: 4, ID: aclUndefinedID},
		{Tag: aclMask, Perm: 4, ID: aclUndefinedID},
		{Tag: aclOther, Perm: 0, ID: aclUndefinedID},
	}
	original := encodePOSIXACL(originalEntries)
	if err := fdSetXattr(fd, aclXattrAccess, original); err != nil { t.Fatal(err) }
	uid := testUID(t)
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }

	_, _, entries := getTestACL(t, file)
	other, ok := entryPerm(entries, aclUser, otherUID)
	if !ok || other != 4 {
		t.Fatalf("önceden maskelenmiş kullanıcının etkin izni korunmalı; got=%v", entries)
	}
	if maskPerm(entries)&6 != 6 {
		t.Fatalf("yeni kullanıcı için ACL maskesi yazmayı içermeli: %v", entries)
	}
	if err := revokeAppACL("app"); err != nil { t.Fatal(err) }
	restored, had, _ := getTestACL(t, file)
	if !had || !bytes.Equal(restored, original) {
		t.Fatalf("değişmeyen ACL birebir geri yüklenmeli: got=%v want=%v", restored, original)
	}
}

func TestMultipleUIDGrantRollsBackOnSecondUIDFailure(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "data.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil { t.Fatal(err) }
	uid1 := testUID(t)
	uid2 := strconv.Itoa(os.Getuid()+40000)
	if uid1 == uid2 { uid2 = strconv.Itoa(os.Getuid()+40001) }
	oldSetter := aclSetAccessXattr
	calls := 0
	aclSetAccessXattr = func(fd int, name string, raw []byte) error {
		calls++
		if calls == 3 { return syscall.EIO } // UID 1: file + root; UID 2: ilk dosya
		return fdSetXattr(fd, name, raw)
	}
	t.Cleanup(func() { aclSetAccessXattr = oldSetter })
	if err := grantWriteMany(root, []string{uid1, uid2}, "app::web"); err == nil {
		t.Fatal("ikinci UID ACL hatası bekleniyordu")
	}
	for _, path := range []string{root, file} {
		_, had, entries := getTestACL(t, path)
		if had {
			for _, uid := range []string{uid1, uid2, strconv.Itoa(os.Getuid())} {
				if _, ok := namedPerm(entries, uid); ok {
					t.Errorf("%s üzerinde başarısız işlemden ACL kaldı (UID %s): %v", path, uid, entries)
				}
			}
		}
	}
	state, err := readACLRegistry()
	if err != nil { t.Fatal(err) }
	if len(state.Grants) != 0 { t.Fatalf("başarısız çoklu UID işleminden kayıt kalmamalı: %+v", state.Grants) }
}


func TestSharedACLReferencesAreRevokedOnlyAfterLastOwner(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "shared.txt")
	if err := os.WriteFile(file, []byte("shared"), 0600); err != nil { t.Fatal(err) }
	uid := testUID(t)
	if err := grantWrite(root, uid, "app-a::web"); err != nil { t.Fatal(err) }
	if err := grantWrite(root, uid, "app-b::web"); err != nil { t.Fatal(err) }

	if err := revokeStaleACL("app-a::web", nil); err != nil { t.Fatal(err) }
	_, had, entries := getTestACL(t, file)
	if !had {
		t.Fatal("ilk uygulama kaldırılınca ortak ACL tamamen silindi")
	}
	if p, ok := namedPerm(entries, uid); !ok || p != 6 {
		t.Fatalf("ikinci uygulamanın ACL izni korunmalı: %v", entries)
	}

	if err := revokeStaleACL("app-b::web", nil); err != nil { t.Fatal(err) }
	_, had, entries = getTestACL(t, file)
	if had {
		if _, ok := namedPerm(entries, uid); ok {
			t.Fatalf("son uygulama kaldırılınca ACL girdisi kaldı: %v", entries)
		}
	}
}

func TestReapplyTightensDirectoryAfterHiddenEntryAppears(t *testing.T) {
	root := t.TempDir()
	uid := testUID(t)
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }
	_, _, before := getTestACL(t, root)
	if p, ok := namedPerm(before, uid); !ok || p != 7 {
		t.Fatalf("ilk uygulamada kök yazılabilir olmalı: %v", before)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=x"), 0644); err != nil { t.Fatal(err) }
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }
	_, _, after := getTestACL(t, root)
	if p, ok := namedPerm(after, uid); !ok || p != 5 {
		t.Fatalf("gizli dosya oluşunca doğrudan üst dizin salt okunur olmalı: %v", after)
	}
	_, hiddenHad, hiddenEntries := getTestACL(t, filepath.Join(root, ".env"))
	if !hiddenHad { t.Fatal("0644 gizli dosyaya uygulama UID'si için deny ACL eklenmeli") }
	if p, ok := namedPerm(hiddenEntries, uid); !ok || p != 0 {
		t.Fatalf("0644 gizli dosya uygulama UID'sine kapalı olmalı: %v", hiddenEntries)
	}
}


func TestHiddenHardlinkCannotBeReachedByVisibleName(t *testing.T) {
	root := t.TempDir()
	hidden := filepath.Join(root, ".env")
	visible := filepath.Join(root, "public.txt")
	if err := os.WriteFile(hidden, []byte("SECRET=x"), 0644); err != nil { t.Fatal(err) }
	if err := os.Link(hidden, visible); err != nil { t.Fatal(err) }
	uid := testUID(t)
	if err := grantWrite(root, uid, "app::web"); err != nil { t.Fatal(err) }
	_, _, hiddenEntries := getTestACL(t, hidden)
	_, _, visibleEntries := getTestACL(t, visible)
	for name, entries := range map[string][]aclEntry{"hidden": hiddenEntries, "visible hard link": visibleEntries} {
		if p, ok := namedPerm(entries, uid); !ok || p != 0 {
			t.Fatalf("%s aynı gizli inode'a gidiyor; uygulama UID'si için kapalı olmalı: %v", name, entries)
		}
	}
}
func TestACLParserRejectsMalformedData(t *testing.T) {
	if _, err := parsePOSIXACL([]byte("bad")); err == nil {
		t.Fatal("bozuk ACL kabul edilmemeli")
	}
	if strings.TrimSpace(aclXattrAccess) == "" { t.Fatal("ACL xattr adı boş") }
}
