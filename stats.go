package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// diskUsage: Kutu verisinin bulunduğu disk (df ile aynı yüzde hesabı)
func diskUsage() (used, total uint64, pct int) {
	var s syscall.Statfs_t
	if syscall.Statfs(dataDir, &s) != nil {
		return
	}
	b := uint64(s.Bsize)
	used = (uint64(s.Blocks) - uint64(s.Bfree)) * b
	free := uint64(s.Bavail) * b
	if used+free > 0 {
		pct = int((used*100 + used + free - 1) / (used + free))
	}
	return used, uint64(s.Blocks) * b, pct
}

func memUsage() (used, total uint64) {
	b, _ := os.ReadFile("/proc/meminfo")
	var free uint64
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) > 1 {
			n, _ := strconv.ParseUint(f[1], 10, 64)
			switch f[0] {
			case "MemTotal:":
				total = n * 1024
			case "MemAvailable:":
				free = n * 1024
			}
		}
	}
	return total - free, total
}

func cpuTimes() (busy, total uint64) {
	b, _ := os.ReadFile("/proc/stat")
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	for i := 1; i < len(f) && i <= 8; i++ {
		n, _ := strconv.ParseUint(f[i], 10, 64)
		total += n
		if i != 4 && i != 5 { // boşta ve disk beklemesi
			busy += n
		}
	}
	return
}

func rows(args ...string) [][]string {
	out, _ := exec.Command("podman", args...).Output()
	var l [][]string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "kutu-") {
			l = append(l, strings.Split(line, "|"))
		}
	}
	return l
}

func resources(w http.ResponseWriter, r *http.Request) {
	type box struct {
		Name, CPU, RAM, Disk string
	}
	b1, t1 := cpuTimes()
	time.Sleep(500 * time.Millisecond)
	b2, t2 := cpuTimes()
	cpu := 0.0
	if t2 > t1 {
		cpu = 100 * float64(b2-b1) / float64(t2-t1)
	}
	boxes := map[string]*box{}
	for _, f := range rows("ps", "-a", "--size", "--format", "{{.Names}}|{{.Size}}") {
		if len(f) == 2 {
			boxes[f[0]] = &box{Name: f[0], Disk: f[1]}
		}
	}
	for _, f := range rows("stats", "--no-stream", "--format", "{{.Name}}|{{.CPUPerc}}|{{.MemUsage}}") {
		if len(f) == 3 && boxes[f[0]] != nil {
			boxes[f[0]].CPU, boxes[f[0]].RAM = f[1], f[2]
		}
	}
	data := map[string]int64{} // uygulama başına veri birimlerinin boyutu
	for _, a := range installed() {
		for _, v := range volumes(a) {
			out, err := exec.Command("podman", "volume", "inspect", "-f", "{{.Mountpoint}}", v).Output()
			if err != nil {
				continue
			}
			filepath.WalkDir(strings.TrimSpace(string(out)), func(_ string, d fs.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() {
					if i, e := d.Info(); e == nil {
						data[a.Name] += i.Size()
					}
				}
				return nil
			})
		}
	}
	du, dt, dp := diskUsage()
	mu_, mt := memUsage()
	list := []*box{}
	for _, b := range boxes {
		list = append(list, b)
	}
	json.NewEncoder(w).Encode(map[string]any{"cpu": cpu, "ramUsed": mu_, "ramTotal": mt,
		"diskUsed": du, "diskTotal": dt, "diskPct": dp, "boxes": list, "data": data})
}
