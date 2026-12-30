package main

// Sunucu klasörü ACL yönetimi. İzinler dosya tanıtıcıları üzerinden uygulanır;
// gizli girdiler, sembolik bağlar ve özel dosyalar ACL kapsamına alınmaz.
// Varsayılan ACL verilmez: sonradan oluşturulan dosyalar KUTU erişimini miras almaz.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	aclXattrAccess = "system.posix_acl_access"
	aclVersion     = uint32(0x0002)
	aclUserObj     = uint16(0x01)
	aclUser        = uint16(0x02)
	aclGroupObj    = uint16(0x04)
	aclGroup       = uint16(0x08)
	aclMask        = uint16(0x10)
	aclOther       = uint16(0x20)
	aclUndefinedID = uint32(0xffffffff)
	atSymlinkNoFollow = 0x100
)

var (
	aclRegistryFile = dataDir + "/klasor-acl.json"
	aclSetAccessXattr = fdSetXattr
)

type aclEntry struct {
	Tag  uint16
	Perm uint16
	ID   uint32
}

type aclOwnerRef struct {
	Owner   string `json:"owner"`
	Root    string `json:"root"`
	RootDev uint64 `json:"root_dev"`
	RootIno uint64 `json:"root_ino"`
}

type aclGrant struct {
	Path         string        `json:"path"`
	UID          string        `json:"uid"`
	Dev          uint64        `json:"dev"`
	Ino          uint64        `json:"ino"`
	HadACL       bool          `json:"had_acl"`
	OriginalACL  []byte        `json:"original_acl,omitempty"`
	OriginalMode uint32        `json:"original_mode"`
	AppliedACL   []byte        `json:"applied_acl"`
	AppliedMode  uint32        `json:"applied_mode"`
	UserPerm     uint16        `json:"user_perm"`
	Owners       []aclOwnerRef `json:"owners"`
}

type aclRegistry struct {
	Version int        `json:"version"`
	Grants  []aclGrant `json:"grants"`
}

type aclChild struct {
	name string
	mode uint32
	dev  uint64
	ino  uint64
}

func fdGetXattr(fd int, name string) ([]byte, bool, error) {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	n, _, errno := syscall.Syscall6(syscall.SYS_FGETXATTR, uintptr(fd), uintptr(unsafe.Pointer(p)), 0, 0, 0, 0)
	runtime.KeepAlive(p)
	if errno == syscall.ENODATA {
		return nil, false, nil
	}
	if errno != 0 {
		return nil, false, errno
	}
	if n == 0 {
		return []byte{}, true, nil
	}
	buf := make([]byte, int(n))
	n, _, errno = syscall.Syscall6(syscall.SYS_FGETXATTR, uintptr(fd), uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	runtime.KeepAlive(p)
	runtime.KeepAlive(buf)
	if errno != 0 {
		return nil, false, errno
	}
	return buf[:int(n)], true, nil
}

func fdSetXattr(fd int, name string, value []byte) error {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	if len(value) == 0 {
		return errors.New("boş ACL xattr yazılamaz")
	}
	_, _, errno := syscall.Syscall6(syscall.SYS_FSETXATTR, uintptr(fd), uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)), 0, 0)
	runtime.KeepAlive(p)
	runtime.KeepAlive(value)
	if errno != 0 {
		return errno
	}
	return nil
}

func fdRemoveXattr(fd int, name string) error {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	_, _, errno := syscall.Syscall6(syscall.SYS_FREMOVEXATTR, uintptr(fd), uintptr(unsafe.Pointer(p)), 0, 0, 0, 0)
	runtime.KeepAlive(p)
	if errno == syscall.ENODATA {
		return nil
	}
	if errno != 0 {
		return errno
	}
	return nil
}

func parsePOSIXACL(raw []byte) ([]aclEntry, error) {
	if len(raw) < 4 || (len(raw)-4)%8 != 0 || binary.LittleEndian.Uint32(raw[:4]) != aclVersion {
		return nil, errors.New("geçersiz POSIX ACL xattr")
	}
	entries := make([]aclEntry, 0, (len(raw)-4)/8)
	for i := 4; i < len(raw); i += 8 {
		e := aclEntry{
			Tag:  binary.LittleEndian.Uint16(raw[i : i+2]),
			Perm: binary.LittleEndian.Uint16(raw[i+2 : i+4]),
			ID:   binary.LittleEndian.Uint32(raw[i+4 : i+8]),
		}
		if e.Perm > 7 {
			return nil, errors.New("geçersiz POSIX ACL izin biti")
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func encodePOSIXACL(entries []aclEntry) []byte {
	// POSIX ACL sırası: owner, named users, owning group, named groups, mask, other.
	sortACL := slices.Clone(entries)
	slices.SortFunc(sortACL, func(a, b aclEntry) int {
		rank := func(e aclEntry) int {
			switch e.Tag {
			case aclUserObj:
				return 0
			case aclUser:
				return 1
			case aclGroupObj:
				return 2
			case aclGroup:
				return 3
			case aclMask:
				return 4
			case aclOther:
				return 5
			default:
				return 6
			}
		}
		ra, rb := rank(a), rank(b)
		if ra != rb {
			return ra - rb
		}
		if ra == 1 || ra == 3 {
			if a.ID < b.ID { return -1 }
			if a.ID > b.ID { return 1 }
		}
		return 0
	})
	out := make([]byte, 4+len(sortACL)*8)
	binary.LittleEndian.PutUint32(out[:4], aclVersion)
	for i, e := range sortACL {
		off := 4 + i*8
		binary.LittleEndian.PutUint16(out[off:off+2], e.Tag)
		binary.LittleEndian.PutUint16(out[off+2:off+4], e.Perm)
		binary.LittleEndian.PutUint32(out[off+4:off+8], e.ID)
	}
	return out
}

func baseACLEntries(mode uint32) []aclEntry {
	return []aclEntry{
		{Tag: aclUserObj, Perm: uint16((mode >> 6) & 7), ID: aclUndefinedID},
		{Tag: aclGroupObj, Perm: uint16((mode >> 3) & 7), ID: aclUndefinedID},
		{Tag: aclOther, Perm: uint16(mode & 7), ID: aclUndefinedID},
	}
}

func aclUserIndex(entries []aclEntry, uid uint32) int {
	return slices.IndexFunc(entries, func(e aclEntry) bool { return e.Tag == aclUser && e.ID == uid })
}

func aclHasNamed(entries []aclEntry) bool {
	return slices.ContainsFunc(entries, func(e aclEntry) bool { return e.Tag == aclUser || e.Tag == aclGroup })
}

func aclMaskIndex(entries []aclEntry) int {
	return slices.IndexFunc(entries, func(e aclEntry) bool { return e.Tag == aclMask })
}

func aclGroupObjIndex(entries []aclEntry) int {
	return slices.IndexFunc(entries, func(e aclEntry) bool { return e.Tag == aclGroupObj })
}

// grantACL widens only the ACL mask needed for the KUTU UID. Existing group-class
// entries are reduced to their previous effective permissions before widening the
// mask, so other users and groups do not gain rights.
func grantACL(raw []byte, hadACL bool, mode, uid, desired uint32) ([]byte, error) {
	var entries []aclEntry
	var err error
	if hadACL {
		entries, err = parsePOSIXACL(raw)
		if err != nil {
			return nil, err
		}
	} else {
		entries = baseACLEntries(mode)
	}
	userIndex := aclUserIndex(entries, uid)
	maskIndex := aclMaskIndex(entries)
	groupIndex := aclGroupObjIndex(entries)
	if groupIndex < 0 {
		return nil, errors.New("ACL içinde group:: girdisi yok")
	}
	oldMask := entries[groupIndex].Perm
	if maskIndex >= 0 {
		oldMask = entries[maskIndex].Perm
	}
	var mask uint16
	for i := range entries {
		switch entries[i].Tag {
		case aclUser:
			if i == userIndex {
				continue // bu girdiyi aşağıda yeni izinle güncelleyeceğiz
			}
			entries[i].Perm &= oldMask
			mask |= entries[i].Perm
		case aclGroupObj, aclGroup:
			entries[i].Perm &= oldMask
			mask |= entries[i].Perm
		}
	}
	newPerm := uint16(desired & 7)
	if userIndex >= 0 {
		entries[userIndex].Perm = newPerm
	} else {
		entries = append(entries, aclEntry{Tag: aclUser, Perm: newPerm, ID: uid})
	}
	mask |= newPerm
	if maskIndex >= 0 {
		entries[maskIndex].Perm = mask
	} else {
		entries = append(entries, aclEntry{Tag: aclMask, Perm: mask, ID: aclUndefinedID})
	}
	return encodePOSIXACL(entries), nil
}

func removeNamedACL(raw []byte, uid uint32) ([]byte, bool, error) {
	entries, err := parsePOSIXACL(raw)
	if err != nil {
		return nil, false, err
	}
	i := aclUserIndex(entries, uid)
	if i < 0 {
		return raw, false, nil
	}
	entries = slices.Delete(entries, i, i+1)
	// Maskeyi yeniden hesaplama. Var olan maskeyi korumak, daha önce chmod ile
	// kısıtlanmış grup izinlerinin geri alma sırasında genişlemesini önler.
	if !aclHasNamed(entries) {
		return nil, true, nil
	}
	return encodePOSIXACL(entries), true, nil
}

func readDirNames(fd int) ([]string, error) {
	// dup() aynı open-file-description offset'ini paylaşır; "." üzerinden
	// yeni bir openat yeni directory stream ve bağımsız offset sağlar.
	dup, err := syscall.Openat(fd, ".", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(dup), "kutu-dir")
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	slices.Sort(names)
	return names, nil
}

func statAtNoFollow(dirfd int, name string) (syscall.Stat_t, error) {
	var st syscall.Stat_t
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return st, err
	}
	_, _, errno := syscall.Syscall6(syscall.SYS_NEWFSTATAT, uintptr(dirfd), uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&st)), atSymlinkNoFollow, 0, 0)
	runtime.KeepAlive(p)
	runtime.KeepAlive(&st)
	if errno != 0 {
		return st, errno
	}
	return st, nil
}

func openChildNoFollow(dirfd int, name string, wantDir bool) (int, error) {
	flags := syscall.O_RDONLY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	if wantDir {
		flags |= syscall.O_DIRECTORY
	}
	return syscall.Openat(dirfd, name, flags, 0)
}

func openAbsDirNoFollow(path string) (int, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return -1, fmt.Errorf("kanonik mutlak klasör yolu gerekli: %s", path)
	}
	fd, err := syscall.Open("/", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		next, e := syscall.Openat(fd, part, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		syscall.Close(fd)
		if e != nil {
			return -1, fmt.Errorf("%s bileşeni güvenli biçimde açılamadı: %w", part, e)
		}
		fd = next
	}
	return fd, nil
}

func sameStat(a, b syscall.Stat_t) bool { return a.Dev == b.Dev && a.Ino == b.Ino }
func grantKey(dev, ino uint64, uid string) string {
	return fmt.Sprintf("%d:%d:%s", dev, ino, uid)
}
func ownerKey(owner string, ref aclOwnerRef) string {
	return owner + "|" + ref.Root + "|" + strconv.FormatUint(ref.RootDev, 10) + "|" + strconv.FormatUint(ref.RootIno, 10)
}
func hasOwnerRef(g aclGrant, owner string, ref aclOwnerRef) bool {
	return slices.ContainsFunc(g.Owners, func(o aclOwnerRef) bool { return o.Owner == owner && o.Root == ref.Root && o.RootDev == ref.RootDev && o.RootIno == ref.RootIno })
}
func grantIndexByInode(state aclRegistry, dev, ino uint64, uid string) int {
	return slices.IndexFunc(state.Grants, func(g aclGrant) bool { return g.Dev == dev && g.Ino == ino && g.UID == uid })
}

func readACLRegistry() (aclRegistry, error) {
	b, err := os.ReadFile(aclRegistryFile)
	if os.IsNotExist(err) {
		return aclRegistry{Version: 2}, nil
	}
	if err != nil {
		return aclRegistry{}, err
	}
	var state aclRegistry
	if err := json.Unmarshal(b, &state); err != nil {
		return state, fmt.Errorf("klasör ACL kayıt dosyası okunamadı: %w", err)
	}
	if state.Version != 2 {
		return state, fmt.Errorf("desteklenmeyen ACL kayıt sürümü: %d", state.Version)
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

func cloneACLRegistry(state aclRegistry) aclRegistry {
	out := aclRegistry{Version: state.Version, Grants: make([]aclGrant, len(state.Grants))}
	for i, g := range state.Grants {
		out.Grants[i] = g
		out.Grants[i].OriginalACL = bytes.Clone(g.OriginalACL)
		out.Grants[i].AppliedACL = bytes.Clone(g.AppliedACL)
		out.Grants[i].Owners = slices.Clone(g.Owners)
	}
	return out
}

func addOwnerRef(g *aclGrant, owner string, ref aclOwnerRef) {
	if !hasOwnerRef(*g, owner, ref) {
		g.Owners = append(g.Owners, ref)
	}
}

func dropOwnerRef(g *aclGrant, owner string, ref aclOwnerRef) {
	g.Owners = slices.DeleteFunc(g.Owners, func(o aclOwnerRef) bool {
		return o.Owner == owner && o.Root == ref.Root && o.RootDev == ref.RootDev && o.RootIno == ref.RootIno
	})
}

func statMode(st syscall.Stat_t) uint32 { return uint32(st.Mode & 07777) }

func restoreACLFD(fd int, g aclGrant) error {
	current, had, err := fdGetXattr(fd, aclXattrAccess)
	if err != nil {
		return err
	}
	if !had {
		return nil // ACL dosyası/düğümü silinmiş ya da yönetici ACL'yi kaldırmış
	}
	if bytes.Equal(current, g.AppliedACL) {
		if g.HadACL {
			if err := fdSetXattr(fd, aclXattrAccess, g.OriginalACL); err != nil {
				return err
			}
		} else {
			if err := fdRemoveXattr(fd, aclXattrAccess); err != nil {
				return err
			}
		}
		return syscall.Fchmod(fd, g.OriginalMode)
	}

	entries, err := parsePOSIXACL(current)
	if err != nil {
		return err
	}
	i := aclUserIndex(entries, mustUID(g.UID))
	if i < 0 || entries[i].Perm != g.UserPerm {
		return nil // yönetici bu girdiyi değiştirmiş; üzerine yazma
	}
	updated, changed, err := removeNamedACL(current, mustUID(g.UID))
	if err != nil || !changed {
		return err
	}
	modeBefore := uint32(0)
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return err
	}
	modeBefore = statMode(st)
	if updated == nil {
		if err := fdRemoveXattr(fd, aclXattrAccess); err != nil {
			return err
		}
		return syscall.Fchmod(fd, modeBefore)
	}
	return fdSetXattr(fd, aclXattrAccess, updated)
}

func mustUID(s string) uint32 {
	n, _ := strconv.ParseUint(s, 10, 32)
	return uint32(n)
}

func applyGrantFD(state *aclRegistry, fd int, path, uid string, uidNum uint32, desired uint32, owner string, rootRef aclOwnerRef, seen map[string]bool) error {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return err
	}
	key := grantKey(uint64(st.Dev), st.Ino, uid)
	seen[key] = true
	if uint32(st.Uid) == uidNum {
		// Bu UID nesnenin sahibidir; named-user ACL yerine user:: izinleri geçerlidir.
		return nil
	}
	idx := grantIndexByInode(*state, uint64(st.Dev), st.Ino, uid)
	current, had, err := fdGetXattr(fd, aclXattrAccess)
	if err != nil {
		return err
	}
	entries := baseACLEntries(statMode(st))
	if had {
		entries, err = parsePOSIXACL(current)
		if err != nil {
			return err
		}
	}
	userIndex := aclUserIndex(entries, uidNum)
	if idx < 0 && userIndex >= 0 {
		return nil // önceden var olan (KUTU tarafından kaydedilmemiş) ACL girdisine dokunma
	}
	var g aclGrant
	if idx >= 0 {
		g = state.Grants[idx]
		if userIndex >= 0 && entries[userIndex].Perm != g.UserPerm {
			return fmt.Errorf("%s: UID %s ACL girdisi dışarıdan değiştirilmiş; üzerine yazılmadı", path, uid)
		}
		if userIndex < 0 {
			// ACL yöneticice kaldırılmışsa yeni durum başlangıç noktası kabul edilir.
			g.HadACL, g.OriginalACL, g.OriginalMode = had, bytes.Clone(current), statMode(st)
		}
	} else {
		g = aclGrant{
			Path: path, UID: uid, Dev: uint64(st.Dev), Ino: st.Ino,
			HadACL: had, OriginalACL: bytes.Clone(current), OriginalMode: statMode(st),
		}
	}
	next, err := grantACL(current, had, statMode(st), uidNum, desired)
	if err != nil {
		return fmt.Errorf("%s: ACL hazırlanamadı: %w", path, err)
	}
	if err := aclSetAccessXattr(fd, aclXattrAccess, next); err != nil {
		return fmt.Errorf("%s: ACL yazılamadı: %w", path, err)
	}
	applied, appliedOK, err := fdGetXattr(fd, aclXattrAccess)
	if err != nil || !appliedOK {
		_ = fdSetXattr(fd, aclXattrAccess, current)
		if err != nil { return err }
		return fmt.Errorf("%s: ACL yazıldı ancak doğrulanamadı", path)
	}
	if idx < 0 {
		state.Grants = append(state.Grants, g)
		idx = len(state.Grants)-1
	}
	g = state.Grants[idx]
	g.Path, g.UserPerm = path, uint16(desired&7)
	g.AppliedACL = bytes.Clone(applied)
	var after syscall.Stat_t
	if err := syscall.Fstat(fd, &after); err != nil {
		_ = fdSetXattr(fd, aclXattrAccess, current)
		return err
	}
	g.AppliedMode = statMode(after)
	addOwnerRef(&g, owner, rootRef)
	state.Grants[idx] = g
	return nil
}


func inodeNodeKey(dev, ino uint64) string {
	return fmt.Sprintf("%d:%d", dev, ino)
}

// collectHiddenInodes gizli bir yolun altındaki tüm normal inode'ları toplar.
// Böylece gizli dosyanın görünür bir hard link'i olsa bile aynı inode açılmaz.
func collectHiddenInodes(fd int, hiddenParent bool, out map[string]bool) error {
	names, err := readDirNames(fd)
	if err != nil {
		return err
	}
	for _, name := range names {
		st, err := statAtNoFollow(fd, name)
		if err != nil {
			return fmt.Errorf("%q taranırken değişti: %w", name, err)
		}
		kind := st.Mode & syscall.S_IFMT
		hidden := hiddenParent || strings.HasPrefix(name, ".")
		if hidden && (kind == syscall.S_IFDIR || kind == syscall.S_IFREG) {
			out[inodeNodeKey(uint64(st.Dev), st.Ino)] = true
		}
		if kind != syscall.S_IFDIR {
			continue
		}
		child, err := openChildNoFollow(fd, name, true)
		if err != nil {
			return fmt.Errorf("%q güvenli açılamadı: %w", name, err)
		}
		var opened syscall.Stat_t
		if err := syscall.Fstat(child, &opened); err != nil {
			syscall.Close(child)
			return err
		}
		if !sameStat(st, opened) {
			syscall.Close(child)
			return fmt.Errorf("%q tarama sırasında başka bir inode oldu", name)
		}
		err = collectHiddenInodes(child, hidden, out)
		syscall.Close(child)
		if err != nil {
			return err
		}
	}
	return nil
}

func sameInodeSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if !b[key] {
			return false
		}
	}
	return true
}

func snapshotDir(fd int) ([]aclChild, bool, error) {
	names, err := readDirNames(fd)
	if err != nil {
		return nil, false, err
	}
	children := make([]aclChild, 0, len(names))
	protected := false
	for _, name := range names {
		st, err := statAtNoFollow(fd, name)
		if err != nil {
			return nil, false, fmt.Errorf("%s dizini taranırken %q değişti: %w", name, name, err)
		}
		kind := st.Mode & syscall.S_IFMT
		excluded := strings.HasPrefix(name, ".") || kind == syscall.S_IFLNK || (kind != syscall.S_IFDIR && kind != syscall.S_IFREG)
		if excluded {
			protected = true
		}
		children = append(children, aclChild{name: name, mode: st.Mode, dev: uint64(st.Dev), ino: st.Ino})
	}
	return children, protected, nil
}

func sameChildren(a, b []aclChild) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].name != b[i].name || a[i].dev != b[i].dev || a[i].ino != b[i].ino ||
			a[i].mode&syscall.S_IFMT != b[i].mode&syscall.S_IFMT {
			return false
		}
	}
	return true
}

func cleanupTrackedSubtree(fd int, path, uid, owner string, rootRef aclOwnerRef, state *aclRegistry, seen map[string]bool) error {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return err
	}
	key := grantKey(uint64(st.Dev), st.Ino, uid)
	seen[key] = true
	if idx := grantIndexByInode(*state, uint64(st.Dev), st.Ino, uid); idx >= 0 {
		g := &state.Grants[idx]
		if hasOwnerRef(*g, owner, rootRef) {
			if len(g.Owners) == 1 {
				if err := restoreACLFD(fd, *g); err != nil {
					return fmt.Errorf("%s: ACL geri alınamadı: %w", path, err)
				}
			}
			dropOwnerRef(g, owner, rootRef)
			if len(g.Owners) == 0 {
				state.Grants = slices.Delete(state.Grants, idx, idx+1)
			}
		}
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return nil
	}
	names, err := readDirNames(fd)
	if err != nil {
		return err
	}
	for _, name := range names {
		childStat, err := statAtNoFollow(fd, name)
		if err != nil {
			continue // silinen girdiler için ACL nesnesi kalmaz
		}
		kind := childStat.Mode & syscall.S_IFMT
		if kind != syscall.S_IFDIR && kind != syscall.S_IFREG {
			continue
		}
		child, err := openChildNoFollow(fd, name, kind == syscall.S_IFDIR)
		if err != nil {
			continue
		}
		var opened syscall.Stat_t
		if err := syscall.Fstat(child, &opened); err == nil && sameStat(childStat, opened) {
			err = cleanupTrackedSubtree(child, filepath.Join(path, name), uid, owner, rootRef, state, seen)
		}
		syscall.Close(child)
		if err != nil {
			return err
		}
	}
	return nil
}

func walkGrantDir(fd int, path, uid string, uidNum uint32, owner string, rootRef aclOwnerRef, state *aclRegistry, seen map[string]bool, hiddenInodes map[string]bool) error {
	children, protected, err := snapshotDir(fd)
	if err != nil {
		return err
	}
	for _, childInfo := range children {
		kind := childInfo.mode & syscall.S_IFMT
		childPath := filepath.Join(path, childInfo.name)
		if strings.HasPrefix(childInfo.name, ".") {
			if kind == syscall.S_IFDIR || kind == syscall.S_IFREG {
				child, e := openChildNoFollow(fd, childInfo.name, kind == syscall.S_IFDIR)
				if e != nil {
					if errors.Is(e, syscall.ENOENT) || errors.Is(e, syscall.ELOOP) {
						protected = true
						continue
					}
					return fmt.Errorf("%s: gizli girdi güvenli açılamadı: %w", childPath, e)
				}
				var opened syscall.Stat_t
				if e = syscall.Fstat(child, &opened); e == nil && uint64(opened.Dev) == childInfo.dev && opened.Ino == childInfo.ino {
					e = cleanupTrackedSubtree(child, childPath, uid, owner, rootRef, state, seen)
					if e == nil {
						// Normal hidden file/directory: app UID için açık deny ACL.
						// Önceden var olan kullanıcı ACL'si applyGrantFD tarafından korunur.
						e = applyGrantFD(state, child, childPath, uid, uidNum, 0, owner, rootRef, seen)
					}
				} else if e == nil {
					e = fmt.Errorf("%s tarama sırasında başka bir inode oldu", childPath)
				}
				syscall.Close(child)
				if e != nil { return e }
			}
			continue
		}
		if kind != syscall.S_IFDIR && kind != syscall.S_IFREG {
			continue
		}
		child, err := openChildNoFollow(fd, childInfo.name, kind == syscall.S_IFDIR)
		if err != nil {
			if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOENT) {
				protected = true
				continue
			}
			return err
		}
		var opened syscall.Stat_t
		if err := syscall.Fstat(child, &opened); err != nil {
			syscall.Close(child)
			return err
		}
		if uint64(opened.Dev) != childInfo.dev || opened.Ino != childInfo.ino {
			syscall.Close(child)
			protected = true
			continue
		}
		if kind == syscall.S_IFDIR {
			err = walkGrantDir(child, childPath, uid, uidNum, owner, rootRef, state, seen, hiddenInodes)
		} else {
			desired := uint32(6)
			if hiddenInodes[inodeNodeKey(uint64(opened.Dev), opened.Ino)] {
				desired = 0 // başka bir gizli ad aynı inode'a işaret ediyor
			}
			err = applyGrantFD(state, child, childPath, uid, uidNum, desired, owner, rootRef, seen)
		}
		syscall.Close(child)
		if err != nil {
			return err
		}
	}
	after, afterProtected, err := snapshotDir(fd)
	if err != nil {
		return err
	}
	if !sameChildren(children, after) {
		return fmt.Errorf("%s tarama sırasında değişti; ACL işlemi geri alındı", path)
	}
	protected = protected || afterProtected
	dirPerm := uint32(7)
	if protected {
		// POSIX ACL'de dosya silme/yeniden adlandırma yetkisi üst dizindedir.
		// Yalnızca gizli/özel girdinin doğrudan bulunduğu dizin kısıtlanır.
		dirPerm = 5
	}
	return applyGrantFD(state, fd, path, uid, uidNum, dirPerm, owner, rootRef, seen)
}

func removeOwnerAtFD(fd int, path, uid, owner string, rootRef aclOwnerRef, state *aclRegistry, seen map[string]bool) error {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return err
	}
	key := grantKey(uint64(st.Dev), st.Ino, uid)
	seen[key] = true
	idx := grantIndexByInode(*state, uint64(st.Dev), st.Ino, uid)
	if idx >= 0 && hasOwnerRef(state.Grants[idx], owner, rootRef) {
		g := &state.Grants[idx]
		if len(g.Owners) == 1 {
			if err := restoreACLFD(fd, *g); err != nil {
				return fmt.Errorf("%s: ACL geri alınamadı: %w", path, err)
			}
		}
		dropOwnerRef(g, owner, rootRef)
		if len(g.Owners) == 0 {
			state.Grants = slices.Delete(state.Grants, idx, idx+1)
		}
	}
	return nil
}

func walkRevokeDir(fd int, path, owner string, rootRef aclOwnerRef, state *aclRegistry, seen map[string]bool) error {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return err
	}
	for i := range state.Grants {
		g := &state.Grants[i]
		if g.Dev == uint64(st.Dev) && g.Ino == st.Ino && hasOwnerRef(*g, owner, rootRef) {
			if len(g.Owners) == 1 {
				if err := restoreACLFD(fd, *g); err != nil {
					return fmt.Errorf("%s: ACL geri alınamadı: %w", path, err)
				}
			}
			dropOwnerRef(g, owner, rootRef)
			seen[grantKey(g.Dev, g.Ino, g.UID)] = true
		}
	}
	state.Grants = slices.DeleteFunc(state.Grants, func(g aclGrant) bool { return len(g.Owners) == 0 })
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return nil
	}
	names, err := readDirNames(fd)
	if err != nil {
		return err
	}
	for _, name := range names {
		childStat, err := statAtNoFollow(fd, name)
		if err != nil {
			continue // dosya silinmişse ACL nesnesi de artık yok
		}
		kind := childStat.Mode & syscall.S_IFMT
		if kind != syscall.S_IFDIR && kind != syscall.S_IFREG {
			continue // sembolik bağ ve özel dosya takip edilmez
		}
		child, err := openChildNoFollow(fd, name, kind == syscall.S_IFDIR)
		if err != nil {
			continue
		}
		var opened syscall.Stat_t
		if err := syscall.Fstat(child, &opened); err == nil && sameStat(childStat, opened) {
			err = walkRevokeDir(child, filepath.Join(path, name), owner, rootRef, state, seen)
		}
		syscall.Close(child)
		if err != nil {
			return err
		}
	}
	return nil
}

func pruneMissingRefs(state *aclRegistry, owner string, rootRef aclOwnerRef, seen map[string]bool) {
	for i := len(state.Grants)-1; i >= 0; i-- {
		g := &state.Grants[i]
		if !hasOwnerRef(*g, owner, rootRef) || seen[grantKey(g.Dev, g.Ino, g.UID)] {
			continue
		}
		st, err := os.Lstat(g.Path)
		if os.IsNotExist(err) {
			// Dosya silindiyse ACL xattr da artık yoktur; kayıt güvenle temizlenebilir.
			dropOwnerRef(g, owner, rootRef)
			if len(g.Owners) == 0 {
				state.Grants = slices.Delete(state.Grants, i, i+1)
			}
			continue
		}
		if err == nil {
			current, ok := st.Sys().(*syscall.Stat_t)
			if ok && (uint64(current.Dev) != g.Dev || current.Ino != g.Ino) {
				// Aynı yolda yeni inode var: eski dosya değiştirildi. Eski inode
				// artık bağlı değilse ACL onunla birlikte yok olmuştur.
				dropOwnerRef(g, owner, rootRef)
				if len(g.Owners) == 0 {
					state.Grants = slices.Delete(state.Grants, i, i+1)
				}
			}
		}
	}
}

func rollbackGrantChanges(rootFD int, rootPath, owner string, rootRef aclOwnerRef, before, current *aclRegistry) error {
	oldByKey := map[string]aclGrant{}
	for _, g := range before.Grants {
		oldByKey[grantKey(g.Dev, g.Ino, g.UID)] = g
	}
	var errs []error
	var visit func(int, string) error
	visit = func(fd int, path string) error {
		var st syscall.Stat_t
		if err := syscall.Fstat(fd, &st); err != nil { return err }
		for i := range current.Grants {
			g := &current.Grants[i]
			if g.Dev != uint64(st.Dev) || g.Ino != st.Ino || !hasOwnerRef(*g, owner, rootRef) { continue }
			old, existed := oldByKey[grantKey(g.Dev, g.Ino, g.UID)]
			if !existed {
				if err := restoreACLFD(fd, *g); err != nil { errs = append(errs, err) }
			} else if !bytes.Equal(g.AppliedACL, old.AppliedACL) {
				if err := fdSetXattr(fd, aclXattrAccess, old.AppliedACL); err != nil { errs = append(errs, err) }
				_ = syscall.Fchmod(fd, old.AppliedMode)
			}
		}
		if st.Mode&syscall.S_IFMT != syscall.S_IFDIR { return nil }
		names, err := readDirNames(fd)
		if err != nil { return err }
		for _, name := range names {
			cs, e := statAtNoFollow(fd, name)
			if e != nil { continue }
			kind := cs.Mode & syscall.S_IFMT
			if kind != syscall.S_IFDIR && kind != syscall.S_IFREG { continue }
			cfd, e := openChildNoFollow(fd, name, kind == syscall.S_IFDIR)
			if e != nil { continue }
			var opened syscall.Stat_t
			if e = syscall.Fstat(cfd, &opened); e == nil && sameStat(cs, opened) {
				e = visit(cfd, filepath.Join(path, name))
			}
			syscall.Close(cfd)
			if e != nil { return e }
		}
		return nil
	}
	if err := visit(rootFD, rootPath); err != nil { errs = append(errs, err) }
	return errors.Join(errs...)
}

func grantWriteMany(host string, uids []string, owner string) error {
	real, err := filepath.EvalSymlinks(host)
	if err != nil || real != host {
		return fmt.Errorf("%s klasörü değişmiş veya sembolik bağ olmuş", host)
	}
	if insideSSH(host) {
		return fmt.Errorf("%s .ssh dizininin içinde; RW bağlantı için izin verilmiyor", host)
	}
	rootFD, err := openAbsDirNoFollow(host)
	if err != nil {
		return err
	}
	defer syscall.Close(rootFD)
	var rootStat syscall.Stat_t
	if err := syscall.Fstat(rootFD, &rootStat); err != nil {
		return err
	}
	rootRef := aclOwnerRef{Owner: owner, Root: host, RootDev: uint64(rootStat.Dev), RootIno: rootStat.Ino}
	// Önceki sürümde host klasörünün sahibi de içerikleri düzenleyebiliyordu;
	// bu davranışı koru, ancak root UID için ACL üretme.
	uids = slices.Clone(uids)
	if rootStat.Uid != 0 {
		uids = append(uids, strconv.FormatUint(uint64(rootStat.Uid), 10))
	}
	state, err := readACLRegistry()
	if err != nil {
		return err
	}
	before := cloneACLRegistry(state)
	rollback := func(cause error) error {
		rbErr := rollbackGrantChanges(rootFD, host, owner, rootRef, &before, &state)
		if rbErr != nil {
			// Geri alma tamamlanamadıysa uygulanan ACL kayıtlarını kaybetme;
			// sonraki işlemde yeniden denenebilsin.
			return errors.Join(cause, fmt.Errorf("ACL geri alma tamamlanamadı; kayıtlar korundu: %w", rbErr), saveACLRegistry(state))
		}
		return errors.Join(cause, saveACLRegistry(before))
	}
	hiddenInodes := map[string]bool{}
	if err := collectHiddenInodes(rootFD, false, hiddenInodes); err != nil {
		return fmt.Errorf("gizli girdiler taranamadı, ACL değişmedi: %w", err)
	}
	seen := map[string]bool{}
	unique := slices.Clone(uids)
	slices.Sort(unique)
	unique = slices.Compact(unique)
	for _, uid := range unique {
		n, err := strconv.ParseUint(uid, 10, 32)
		if err != nil || n == 0 {
			return rollback(fmt.Errorf("geçersiz konteyner UID: %q", uid))
		}
		if err := walkGrantDir(rootFD, host, uid, uint32(n), owner, rootRef, &state, seen, hiddenInodes); err != nil {
			return rollback(err)
		}
	}
	hiddenAfter := map[string]bool{}
	if err := collectHiddenInodes(rootFD, false, hiddenAfter); err != nil {
		return rollback(fmt.Errorf("gizli girdiler tarama sırasında değişti: %w", err))
	}
	if !sameInodeSet(hiddenInodes, hiddenAfter) {
		return rollback(errors.New("gizli inode kümesi ACL taraması sırasında değişti; ACL işlemi geri alındı"))
	}
	checkFD, err := openAbsDirNoFollow(host)
	if err != nil {
		return rollback(err)
	}
	var checkStat syscall.Stat_t
	err = syscall.Fstat(checkFD, &checkStat)
	syscall.Close(checkFD)
	if err != nil || !sameStat(rootStat, checkStat) {
		return rollback(errors.Join(errors.New("klasör yolu ACL işlemi sırasında başka bir nesneye dönüştü"), err))
	}
	pruneMissingRefs(&state, owner, rootRef, seen)
	if err := saveACLRegistry(state); err != nil {
		return rollback(err)
	}
	return nil
}

func grantWrite(host, uid, owner string) error {
	return grantWriteMany(host, []string{uid}, owner)
}

func revokeOwnerRoot(owner string, rootRef aclOwnerRef) error {
	state, err := readACLRegistry()
	if err != nil {
		return err
	}
	rootFD, err := openAbsDirNoFollow(rootRef.Root)
	if os.IsNotExist(err) {
		for i := len(state.Grants)-1; i >= 0; i-- {
			g := &state.Grants[i]
			if hasOwnerRef(*g, owner, rootRef) {
				dropOwnerRef(g, owner, rootRef)
				if len(g.Owners) == 0 {
					state.Grants = slices.Delete(state.Grants, i, i+1)
				}
			}
		}
		return saveACLRegistry(state)
	}
	if err != nil {
		return err
	}
	defer syscall.Close(rootFD)
	var rootStat syscall.Stat_t
	if err := syscall.Fstat(rootFD, &rootStat); err != nil {
		return err
	}
	if uint64(rootStat.Dev) != rootRef.RootDev || rootStat.Ino != rootRef.RootIno {
		return fmt.Errorf("%s klasörünün kimliği değişmiş; ACL otomatik geri alınmadı", rootRef.Root)
	}
	seen := map[string]bool{}
	if err := walkRevokeDir(rootFD, rootRef.Root, owner, rootRef, &state, seen); err != nil {
		return err
	}
	pruneMissingRefs(&state, owner, rootRef, seen)
	return saveACLRegistry(state)
}

func revokeStaleACL(owner string, activeRoots []string) error {
	state, err := readACLRegistry()
	if err != nil {
		return err
	}
	active := map[string]bool{}
	for _, path := range activeRoots {
		fd, e := openAbsDirNoFollow(path)
		if e != nil { continue }
		var st syscall.Stat_t
		e = syscall.Fstat(fd, &st)
		syscall.Close(fd)
		if e == nil {
			active[ownerKey(owner, aclOwnerRef{Root: path, RootDev: uint64(st.Dev), RootIno: st.Ino})] = true
		}
	}
	refs := []aclOwnerRef{}
	for _, g := range state.Grants {
		for _, ref := range g.Owners {
			if ref.Owner == owner && !active[ownerKey(owner, ref)] && !slices.ContainsFunc(refs, func(x aclOwnerRef) bool { return x.Root == ref.Root && x.RootDev == ref.RootDev && x.RootIno == ref.RootIno }) {
				refs = append(refs, ref)
			}
		}
	}
	var errs []error
	for _, ref := range refs {
		if err := revokeOwnerRoot(owner, ref); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func revokeAppACL(app string) error {
	state, err := readACLRegistry()
	if err != nil {
		return err
	}
	type pair struct { owner string; ref aclOwnerRef }
	var refs []pair
	prefix := app + "::"
	for _, g := range state.Grants {
		for _, ref := range g.Owners {
			if strings.HasPrefix(ref.Owner, prefix) && !slices.ContainsFunc(refs, func(p pair) bool { return p.owner == ref.Owner && p.ref.Root == ref.Root && p.ref.RootDev == ref.RootDev && p.ref.RootIno == ref.RootIno }) {
				refs = append(refs, pair{ref.Owner, ref})
			}
		}
	}
	var errs []error
	for _, p := range refs {
		if err := revokeOwnerRoot(p.owner, p.ref); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// hasSSH .ssh klasörünü tüm derinliklerde, gizli dizinlerin altında da arar.
// Okuma hatasında güvenli tarafta kalır ve risk var kabul eder.

func reconcileAppACL(app App) error {
	state, err := readACLRegistry()
	if err != nil {
		return err
	}
	prefix := app.Name + "::"
	services := make(map[string]Service, len(app.Services))
	for _, svc := range app.Services {
		services[svc.Name] = svc
	}
	var owners []string
	for _, g := range state.Grants {
		for _, ref := range g.Owners {
			if strings.HasPrefix(ref.Owner, prefix) && !slices.Contains(owners, ref.Owner) {
				owners = append(owners, ref.Owner)
			}
		}
	}
	slices.Sort(owners)
	var errs []error
	for _, owner := range owners {
		name := strings.TrimPrefix(owner, prefix)
		svc, exists := services[name]
		var active []string
		if exists {
			active = writableFolderRoots(svc.Folders)
		}
		if err := revokeStaleACL(owner, active); err != nil {
			errs = append(errs, fmt.Errorf("%s: eski klasör izinleri geri alınamadı: %w", owner, err))
		}
	}
	return errors.Join(errs...)
}

func hasSSH(dir string) bool {
	if insideSSH(dir) {
		return true
	}
	found := false
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path != dir && entry.Name() == ".ssh" {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found || err != nil
}

func insideSSH(path string) bool {
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		if filepath.Base(p) == ".ssh" {
			return true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false
		}
	}
}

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

func canWrite(name, user, target string) bool {
	return exec.Command("podman", "exec", "--user", user, name, "sh", "-c",
		`f="$1/.kutu-yazma-$$"; : > "$f" && rm -f "$f"`, "sh", target).Run() == nil
}

func checkWrite(app, svc, name string, folders []string, grant bool) {
	out, _ := exec.Command("podman", "exec", name, "sh", "-c", "cat /proc/[0-9]*/status 2>/dev/null").Output()
	var users []string
	for _, u := range processUsers(string(out)) {
		uid, _, _ := strings.Cut(u, ":")
		if !slices.Contains(users, uid) {
			users = append(users, uid)
		}
	}
	owner := app + "::" + svc
	for _, f := range folders {
		host, target, write, err := splitFolder(f)
		if err != nil || !write {
			continue
		}
		if grant {
			if len(users) == 0 {
				fmt.Printf("  ! %s: konteyner UID bilgisi okunamadı; mevcut ACL kayıtları değiştirilmedi\n", host)
				continue
			}
			// Uygulama tarama sırasında dosya taşıyıp ACL kapsamını değiştirmesin.
			paused := false
			if boxState(name) == "true" {
				if err := podman("pause", name); err != nil {
					fmt.Printf("  ! %s: konteyner duraklatılamadı; ACL verilmedi: %v\n", host, err)
					continue
				}
				paused = true
			}
			err = grantWriteMany(host, users, owner)
			if paused {
				err = errors.Join(err, podman("unpause", name))
			}
			if err != nil {
				fmt.Printf("  ! %s: yazma izni uygulanamadı: %v\n", host, err)
				continue
			}
		}
		for _, u := range processUsers(string(out)) {
			if canWrite(name, u, target) {
				continue
			}
			fmt.Printf("  ! %s: uygulama kullanıcısı (%s) bağlama köküne yazamıyor; aynı dizinde gizli/özel dosya varsa bu dizin bilinçli olarak salt okunur bırakılır\n", host, u)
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
