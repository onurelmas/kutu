package main

import "strconv"

const (
	defaultRAM   = "512m"
	defaultProcs = 512
)

// Podman'ın varsayılan yetkilerinden uygulamaların genelde ihtiyaç duymadıkları
var dropCaps = []string{"NET_RAW", "MKNOD", "AUDIT_WRITE", "SETFCAP", "SETPCAP", "SYS_CHROOT"}

// limitArgs: her konteynere uygulanan kısıtlar (deneme çalıştırması dahil)
func limitArgs(s Service) []string {
	ram, procs := s.RAM, s.Procs
	if ram == "" {
		ram = defaultRAM
	}
	if procs <= 0 {
		procs = defaultProcs
	}
	// Bu süre dolmadan SIGKILL gönderilmez. Verisi olan servise (veritabanı) uzun süre tanınır;
	// düzgün kapanan uygulama süreyi beklemeden hemen kapanır.
	wait := s.Stop
	if wait <= 0 {
		wait = 10
		if len(s.Data) > 0 {
			wait = 120
		}
	}
	args := []string{"--memory", ram, "--pids-limit", strconv.Itoa(procs), "--stop-timeout", strconv.Itoa(wait)}
	if s.Restrict == "gevsek" { // kutu.yaml: kisit: gevsek
		return args
	}
	args = append(args, "--security-opt", "no-new-privileges")
	for _, c := range dropCaps {
		args = append(args, "--cap-drop", c)
	}
	// Dockerfile'dan derlenen uygulamalarda küçük bir init süreci SIGTERM'i iletir,
	// böylece durdurma 10 saniye bekleyip SIGKILL'e düşmez
	if s.Image == "" {
		for _, p := range []string{"/usr/libexec/podman/catatonit", "/usr/bin/catatonit", "/usr/local/libexec/podman/catatonit", "/usr/lib/podman/catatonit"} {
			if exists(p) {
				return append(args, "--init", "--init-path", p)
			}
		}
	}
	return args
}
