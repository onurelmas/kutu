package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	buildRAM  = "1g"
	buildTime = 20 * time.Minute
	buildDisk = 5 << 30 // derleme sırasında en fazla bu kadar disk tüketilebilir
	minFree   = 1 << 30 // boş alan bunun altına inerse derleme durur
)

func freeBytes() uint64 {
	var st syscall.Statfs_t
	if syscall.Statfs("/var/lib/containers", &st) != nil && syscall.Statfs("/", &st) != nil {
		return 1 << 62 // ölçülemiyorsa disk yüzünden durdurma
	}
	return st.Bavail * uint64(st.Bsize)
}

// buildImage: RAM, süre ve disk sınırıyla derler
func buildImage(tag, dir string) error {
	start := freeBytes()
	if start < minFree {
		return errors.New("diskte 1 GB'tan az yer var, derleme başlatılmadı")
	}
	ctx, cancel := context.WithTimeout(context.Background(), buildTime)
	defer cancel()
	c := exec.CommandContext(ctx, "podman", "build", "--memory", buildRAM, "-t", tag, dir)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // alt süreçler de durdurulabilsin
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	c.WaitDelay = 10 * time.Second
	full := false
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Second):
				if now := freeBytes(); now < minFree || (start > now && start-now > buildDisk) {
					full = true
					cancel()
					return
				}
			}
		}
	}()
	err := c.Run()
	close(stop)
	<-stopped
	switch {
	case full:
		return errors.New("derleme disk sınırını aştı ve durduruldu")
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("derleme %v içinde bitmedi ve durduruldu", buildTime)
	}
	return err
}
