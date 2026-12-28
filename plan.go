package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	hourFile   = dataDir + "/yedek-saati"
	keepFile   = dataDir + "/saklama" // son,gün,hafta,ay
	verifyMark = dataDir + "/.dogrulama"
)

func backupHour() string {
	b, _ := os.ReadFile(hourFile)
	if _, err := time.Parse("15:04", string(b)); err != nil {
		return "03:00"
	}
	return string(b)
}

func keep() []string {
	b, _ := os.ReadFile(keepFile)
	if p := strings.Split(string(b), ","); len(p) == 4 {
		return p
	}
	return []string{"10", "7", "4", "12"}
}

// lastDue: en son geçmiş planlı yedek zamanı. Bilgisayar o saatte kapalıysa açılınca alınır.
func lastDue(now time.Time) time.Time {
	t, _ := time.Parse("15:04", backupHour())
	due := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
	if due.After(now) {
		due = due.AddDate(0, 0, -1)
	}
	return due
}

func applyKeep(conf string) error {
	k := keep()
	return kopiaAt(conf, "policy", "set", "--global", "--keep-latest="+k[0], "--keep-hourly=0",
		"--keep-daily="+k[1], "--keep-weekly="+k[2], "--keep-monthly="+k[3], "--keep-annual=0").Run()
}

func savePlan(hour, values string) error {
	if _, err := time.Parse("15:04", hour); err != nil {
		return errors.New("saat SS:DD biçiminde olmalı, örneğin 03:00")
	}
	p := strings.Split(values, ",")
	for i, v := range p {
		n, err := strconv.Atoi(v)
		if len(p) != 4 || err != nil || n < 0 || n > 1000 || (i == 0 && n < 1) {
			return errors.New("saklama sayıları 0-1000 arası olmalı, son yedek sayısı en az 1")
		}
	}
	if err := os.WriteFile(hourFile, []byte(hour), 0600); err != nil {
		return err
	}
	return os.WriteFile(keepFile, []byte(values), 0600)
}

// verify: depolardaki yedeklerin tamamını okuyup sağlam olduğunu denetler
func verifyBackups() error {
	if err := repo(); err != nil {
		return err
	}
	confs := []string{repoConf}
	if offsitePath() != "" {
		if !exists(offsiteConf) {
			return errors.New("dış depo henüz açılmadı, önce bir yedek al")
		}
		confs = append(confs, offsiteConf)
	}
	for i, c := range confs {
		cmd := kopiaAt(c, "snapshot", "verify", "--verify-files-percent=100")
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s yedek deposu doğrulanamadı: %w", []string{"yerel", "dış"}[i], err)
		}
		fmt.Println([]string{"Yerel", "Dış"}[i], "yedekler sağlam.")
	}
	return os.WriteFile(verifyMark, nil, 0600)
}
