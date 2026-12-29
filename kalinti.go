package main

// Silinen uygulamalardan kalan veri birimleri: listeleme ve kalıcı silme.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
)

type leftover struct {
	Name    string   `json:"ad"` // uygulama adı; kaydı yoksa birimin kendi adı
	Volumes []string `json:"birimler"`
}

// groupLeftovers: boşta duran kutu- birimlerinden kurulu uygulamalara ait olanları
// ayırır, kalanları silinen uygulamaya göre toplar.
func groupLeftovers(unused []string, installed map[string]bool, records map[string][]string) []leftover {
	owner, claimed := map[string]string{}, map[string]bool{}
	for app, vols := range records {
		for _, v := range vols {
			if installed[app] {
				claimed[v] = true
			} else {
				owner[v] = app
			}
		}
	}
	group := map[string][]string{}
	for _, v := range unused {
		if !strings.HasPrefix(v, "kutu-") || claimed[v] {
			continue
		}
		name := owner[v]
		if name == "" {
			name = v
		}
		group[name] = append(group[name], v)
	}
	l := []leftover{}
	for name, vols := range group {
		slices.Sort(vols)
		l = append(l, leftover{name, vols})
	}
	slices.SortFunc(l, func(a, b leftover) int { return strings.Compare(a.Name, b.Name) })
	return l
}

func findLeftovers() ([]leftover, error) {
	// dangling: hiçbir konteynerin bağlı olmadığı birimler
	out, err := exec.Command("podman", "volume", "ls", "--filter", "dangling=true", "--format", "{{.Name}}").Output()
	if err != nil {
		return nil, fmt.Errorf("veri birimleri listelenemedi: %w", err)
	}
	installed, records := map[string]bool{}, map[string][]string{}
	dirs, err := os.ReadDir(appsDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, e := range dirs {
		if !e.IsDir() {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(e.Name(), ".aday-"), ".eski-")
		if !nameRe.MatchString(name) {
			continue
		}
		installed[name] = true
		// bekleyen ya da önceki sürümün birimleri de korunur
		if a, err := load(appsDir + "/" + e.Name()); err == nil {
			records[a.Name] = append(records[a.Name], volumes(assignSlots(a, readSlots(a.Name), nil))...)
			installed[a.Name] = true
		}
	}
	files, err := os.ReadDir(slotDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), ".yaml")
		if !ok || !nameRe.MatchString(name) {
			continue
		}
		for svc, paths := range readSlots(name) {
			for _, n := range paths {
				records[name] = append(records[name], fmt.Sprintf("kutu-%s-%s-%d", name, svc, n))
			}
		}
	}
	return groupLeftovers(strings.Fields(string(out)), installed, records), nil
}

// removeLeftover: kilit çağırandadır. Liste kilit altında yeniden hesaplanır,
// yalnızca hâlâ kalıntı olan birimler silinir.
func removeLeftover(name string) error {
	l, err := findLeftovers()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(l, func(x leftover) bool { return x.Name == name })
	if i < 0 {
		return errors.New("bu adla silinecek kalıntı veri yok")
	}
	for _, v := range l[i].Volumes {
		if err := podman("volume", "rm", v); err != nil {
			return fmt.Errorf("%s silinemedi: %w", v, err)
		}
		done("%s silindi", v)
	}
	return nil
}

func leftoverList(w http.ResponseWriter, r *http.Request) {
	l, err := findLeftovers()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	json.NewEncoder(w).Encode(l)
}
