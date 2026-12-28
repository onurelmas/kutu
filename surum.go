// Güncelleme güvenliği: veri birimlerinin yola bağlanması, sürüm farkı ve eski veri.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// slot: j. veri klasörünün birim numarası. Eski kurulumlarda sıranın kendisidir.
func slot(s Service, j int) int {
	if j < len(s.Slots) {
		return s.Slots[j]
	}
	return j
}

// slotMap: servis -> veri yolu -> birim numarası
type slotMap map[string]map[string]int

var slotDir = dataDir + "/birimler" // uygulama silinse de kalır

func readSlots(app string) slotMap {
	m := slotMap{}
	b, err := os.ReadFile(filepath.Join(slotDir, app+".yaml"))
	if err == nil && yaml.Unmarshal(b, &m) != nil {
		return slotMap{}
	}
	return m
}

func (m slotMap) add(a App) {
	for _, s := range a.Services {
		for j, d := range s.Data {
			if m[s.Name] == nil {
				m[s.Name] = map[string]int{}
			}
			m[s.Name][path.Clean(d)] = slot(s, j)
		}
	}
}

// knownSlots: geçmiş kayıt, üzerine kurulu sürüm
func knownSlots(app string) slotMap {
	m := readSlots(app)
	if a, err := load(filepath.Join(appsDir, app)); err == nil {
		m.add(a)
	}
	return m
}

func saveSlots(app string, m slotMap) error {
	if err := os.MkdirAll(slotDir, 0700); err != nil {
		return err
	}
	b, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(slotDir, app+".yaml"), b, 0600)
}

func rememberSlots(a App) {
	m := readSlots(a.Name)
	m.add(a)
	if err := saveSlots(a.Name, m); err != nil {
		fmt.Println("UYARI: birim eşleşmesi kaydedilemedi:", err)
	}
}

// assignSlots: bilinen yol kendi birimini alır; yeni yol, başka yola ait olmayan ilk numarayı.
// inUse, kaydı olmayan ama sunucuda duran birimin üzerine yeni yol bağlanmasını önler.
func assignSlots(a App, known slotMap, inUse func(string) bool) App {
	a.Services = append([]Service(nil), a.Services...)
	for i := range a.Services {
		s := &a.Services[i]
		old := known[s.Name]
		taken := map[int]bool{}
		for _, n := range old {
			taken[n] = true
		}
		slots, seen, plain, next := make([]int, len(s.Data)), map[string]bool{}, true, 0
		for j, d := range s.Data {
			d = path.Clean(d)
			n, ok := old[d]
			if !ok || seen[d] {
				for taken[next] || (len(old) > 0 && inUse != nil && inUse(fmt.Sprintf("kutu-%s-%s-%d", a.Name, s.Name, next))) {
					next++
				}
				n = next
				taken[n] = true
			}
			seen[d] = true
			slots[j] = n
			plain = plain && n == j
		}
		s.Slots = slots
		if plain {
			s.Slots = nil // kutu.yaml eskisi gibi kalır
		}
	}
	return a
}

// dataRisks: yeni sürümün bağlamayacağı mevcut veri klasörleri
func dataRisks(old, next App) (l []string) {
	for _, o := range old.Services {
		i := slices.IndexFunc(next.Services, func(s Service) bool { return s.Name == o.Name })
		for _, d := range o.Data {
			switch {
			case i < 0:
				l = append(l, fmt.Sprintf("%s: servis yok (ya da adı değişti), %q verisi bağlanmayacak", o.Name, d))
			case !slices.ContainsFunc(next.Services[i].Data, func(x string) bool { return path.Clean(x) == path.Clean(d) }):
				l = append(l, fmt.Sprintf("%s: %q listeden çıktı ya da yolu değişti, verisi bağlanmayacak", o.Name, d))
			}
		}
	}
	return l
}

// changes: iki sürüm arasındaki bütün farklar. Değişken değerleri (parola olabilir) yazılmaz.
func changes(old, next App) (l []string) {
	byName := func(a App) map[string]Service {
		m := map[string]Service{}
		for _, s := range a.Services {
			m[s.Name] = s
		}
		return m
	}
	o, n := byName(old), byName(next)
	for name := range o {
		if _, ok := n[name]; !ok {
			l = append(l, "- servis kaldırıldı: "+name)
		}
	}
	for name, s := range n {
		p, ok := o[name]
		if !ok {
			l = append(l, "+ yeni servis: "+name)
			continue
		}
		diff := func(what string, a, b any) {
			if x, y := fmt.Sprintf("%q", fmt.Sprint(a)), fmt.Sprintf("%q", fmt.Sprint(b)); x != y {
				l = append(l, fmt.Sprintf("~ %s: %s %s -> %s", name, what, x, y))
			}
		}
		diff("imaj", p.Image, s.Image)
		diff("Dockerfile klasörü", p.Dir, s.Dir)
		diff("konteyner portu", p.Port, s.Port)
		diff("dış port", hostPort(p), hostPort(s))
		diff("alan adı", p.Domain, s.Domain)
		diff("RAM", p.RAM, s.RAM)
		diff("CPU", p.CPU, s.CPU)
		diff("kopya sayısı", p.Count, s.Count)
		diff("bağlı uygulamalar", p.Links, s.Links)
		diff("sağlık kontrolü", p.Health, s.Health)
		diff("kapanma süresi", p.Stop, s.Stop)
		diff("süreç sınırı", p.Procs, s.Procs)
		diff("güvenlik kısıtı", p.Restrict, s.Restrict)
		diff("döküm", p.Dump, s.Dump)
		for _, d := range p.Data {
			if !slices.Contains(s.Data, d) {
				l = append(l, fmt.Sprintf("- %s: veri klasörü %q", name, d))
			}
		}
		for _, d := range s.Data {
			if !slices.Contains(p.Data, d) {
				l = append(l, fmt.Sprintf("+ %s: veri klasörü %q", name, d))
			}
		}
		for k, v := range p.Env {
			if w, ok := s.Env[k]; !ok {
				l = append(l, fmt.Sprintf("- %s: değişken %q", name, k))
			} else if v != w && !(k == dbKey(p) && len(p.Data) > 0) { // veritabanı parolası korunur
				l = append(l, fmt.Sprintf("~ %s: değişken %q değişti", name, k))
			}
		}
		for k := range s.Env {
			if _, ok := p.Env[k]; !ok {
				l = append(l, fmt.Sprintf("+ %s: değişken %q", name, k))
			}
		}
	}
	sort.Strings(l)
	return l
}

// leftovers: kurulu olmayan bu ada ait, sunucuda duran veri birimleri
func leftovers(a App) (l []string) {
	known := readSlots(a.Name)
	names := volumes(assignSlots(a, known, nil))
	for svc, paths := range known {
		for _, n := range paths {
			names = append(names, fmt.Sprintf("kutu-%s-%s-%d", a.Name, svc, n))
		}
	}
	slices.Sort(names)
	for _, v := range slices.Compact(names) {
		if volumeExists(v) {
			l = append(l, v)
		}
	}
	return l
}

// editManifest: zip'teki kutu.yaml'ı diğer alanlarını koruyarak değiştirir
func editManifest(dir string, f func(doc map[string]any, services []map[string]any)) error {
	file := filepath.Join(dir, "kutu.yaml")
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	doc := map[string]any{}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return err
	}
	list, _ := doc["servisler"].([]any)
	services := make([]map[string]any, len(list))
	for i := range list {
		services[i], _ = list[i].(map[string]any)
		if services[i] == nil {
			return errors.New("kutu.yaml: servis tanımı geçersiz")
		}
	}
	f(doc, services)
	out, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	return os.WriteFile(file, out, 0600)
}

// keepInstalled: güncellemede kurulu ayarlar zip'tekilerin önüne geçer: dış port, alan adı,
// RAM, CPU, kopya sayısı, bağlantılar ve mevcut değişken değerleri. Panel ayarları ayrıca
// load() sırasında uygulanır; bu yüzden burada kurulu kutu.yaml'ın ham hali okunur.
func keepInstalled(root, name string) error {
	cur := filepath.Join(appsDir, name)
	b, err := os.ReadFile(filepath.Join(cur, "kutu.yaml"))
	if err != nil {
		return err
	}
	var old App
	if err := yaml.Unmarshal(b, &old); err != nil {
		return err
	}
	mergeSecrets(&old, cur)
	var kept []string
	err = editManifest(root, func(_ map[string]any, services []map[string]any) {
		kept = keepSettings(old, services)
	})
	for _, k := range kept {
		fmt.Println("Kurulu ayar korundu:", k)
	}
	return err
}

// keepSettings: kept, zip'te farklı olup yok sayılan ayarlardır (değerleri yazılmaz)
func keepSettings(old App, services []map[string]any) (kept []string) {
	for _, s := range services {
		name, _ := s["ad"].(string)
		i := slices.IndexFunc(old.Services, func(o Service) bool { return o.Name == name })
		if i < 0 {
			continue // yeni servis: zip'ten
		}
		o := old.Services[i]
		set := func(key, label string, v any, empty bool) {
			was, had := s[key]
			if had && (empty || fmt.Sprint(was) != fmt.Sprint(v)) {
				kept = append(kept, name+" "+label)
			}
			if empty {
				delete(s, key)
			} else {
				s[key] = v
			}
		}
		if port, _ := s["port"].(int); port > 0 && hostPort(o) > 0 {
			if _, had := s["disport"]; had || hostPort(o) != port {
				set("disport", "dış port", hostPort(o), false)
			}
		}
		set("alan", "alan adı", o.Domain, o.Domain == "")
		set("ram", "RAM", o.RAM, o.RAM == "")
		set("cpu", "CPU", o.CPU, o.CPU == 0)
		set("adet", "kopya sayısı", o.Count, o.Count == 0)
		if len(o.Links) > 0 { // eski bağlantı kalır, yenisi eklenir ve onayda görünür
			links := slices.Clone(o.Links)
			list, _ := s["bagli"].([]any)
			for _, l := range list {
				if v, ok := l.(string); ok && !slices.Contains(links, v) {
					links = append(links, v)
				}
			}
			s["bagli"] = links
		}
		if len(o.Env) > 0 {
			env, _ := s["env"].(map[string]any)
			if env == nil {
				env = map[string]any{}
				s["env"] = env
			}
			for k, v := range o.Env {
				if was, had := env[k]; had && was != nil && fmt.Sprint(was) != "" && fmt.Sprint(was) != v {
					kept = append(kept, name+" değişken "+k)
				}
				env[k] = v
			}
		}
	}
	sort.Strings(kept)
	return kept
}

func domainTaken(d string) bool {
	if d == "" {
		return false
	}
	if d == netConfig().Domain {
		return true
	}
	for _, o := range installed() {
		if slices.ContainsFunc(o.Services, func(s Service) bool { return s.Domain == d }) {
			return true
		}
	}
	return false
}

// newApp: yeni kurulumun ikinci adımı. Ad seçilmemiş ya da seçim geçersizse sorar (ask).
func newApp(root string, c choice) (a App, ask bool, err error) {
	if a, err = load(root); err != nil && c.Name == "" {
		return a, false, err
	}
	question := func(a App, problem string) (App, bool, error) {
		m := suggestions(a)
		if n, _ := m["ad"].(string); exists(filepath.Join(appsDir, n)) || exists(candidate(n)) {
			m["ad"] = otherName(n)
		}
		m["hata"] = problem
		if problem != "" {
			fmt.Println(problem)
		}
		fmt.Println(`Yeni uygulama için ad gerekli. Komut satırı: kutud yukle <zip> "" '{"ad":"yeni-ad"}'`)
		return a, true, tell("YENI", m)
	}
	switch {
	case c.Name == "":
		return question(a, "")
	case !nameRe.MatchString(c.Name):
		if err := editManifest(root, func(doc map[string]any, _ []map[string]any) { doc["ad"] = "uygulama" }); err != nil {
			return a, false, err
		}
		if a, err = load(root); err != nil {
			return a, false, err
		}
		return question(a, "Ad küçük harf, rakam ve tireden oluşmalı")
	case err != nil:
		return a, false, err
	case exists(filepath.Join(appsDir, c.Name)) || exists(candidate(c.Name)):
		return question(a, "Bu adda bir uygulama ya da bekleyen yükleme var: "+c.Name)
	}
	main, used := mainService(a), usedPorts()
	ports, domains := map[int]int{}, map[int]string{}
	if main >= 0 && c.Port != "" {
		p, e := strconv.Atoi(c.Port)
		if e != nil || p < 1024 || p > 65535 || used[p] {
			return question(a, "1024-65535 arasında boş bir port seçin")
		}
		d := strings.ToLower(strings.TrimSpace(c.Domain))
		if d != "" && (!domainRe.MatchString(d) || domainTaken(d)) {
			return question(a, "Alan adı geçersiz ya da kullanımda")
		}
		ports[main], domains[main], used[p] = p, d, true
	}
	for i, s := range a.Services { // kalan dolu port ve alan adları kendiliğinden çözülür
		if _, chosen := ports[i]; chosen {
			continue
		}
		if p := hostPort(s); p != 0 && used[p] {
			free, err := freePort(p, used)
			if err != nil {
				return a, false, err
			}
			ports[i] = free
			fmt.Println(s.Name, "portu dolu olduğu için", free, "oldu")
		} else {
			used[p] = true
		}
		if domainTaken(s.Domain) {
			domains[i] = ""
			fmt.Println(s.Name, "alan adı dolu olduğu için kaldırıldı:", s.Domain)
		}
	}
	if err = editManifest(root, func(_ map[string]any, services []map[string]any) {
		for i, s := range services {
			if p, ok := ports[i]; ok {
				s["disport"] = p
			}
			if d, ok := domains[i]; ok {
				if d == "" {
					delete(s, "alan")
				} else {
					s["alan"] = d
				}
			}
		}
	}); err != nil {
		return a, false, err
	}
	a, err = load(root)
	return a, false, err
}

// updateCommand: kutud guncelle <ad> <zip> [onay [seçimler]]
func updateCommand(args []string) error {
	c := choice{}
	approval := ""
	if len(args) > 2 {
		approval = args[2]
	}
	if len(args) > 3 {
		if err := json.Unmarshal([]byte(args[3]), &c); err != nil {
			return err
		}
	}
	if !nameRe.MatchString(args[0]) {
		return errors.New("geçersiz uygulama adı")
	}
	c.Target = args[0]
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return upload(args[1], approval, string(b))
}

// tell: panelin okuduğu "İŞARET: {json}" satırı
func tell(mark string, v any) error {
	b, err := json.Marshal(v)
	if err == nil {
		fmt.Println(mark+":", string(b))
	}
	return err
}

func otherName(name string) string {
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s-%d", strings.TrimSuffix(name[:min(len(name), 27)], "-"), i)
		if !exists(filepath.Join(appsDir, n)) && !exists(candidate(n)) {
			return n
		}
	}
}
