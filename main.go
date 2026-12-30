package main

import (
	"fmt"
	"log"
	"os"
	"slices"
)

const version = "0.57.0"

func main() {
	if len(os.Args) == 1 {
		go watch()
		go schedule()
		go watchDisk()
		go collect()
		go runTasks()
		go balance()
		log.Fatal(serve())
	}
	var err error
	switch {
	case os.Args[1] == "kurulum-ac":
		err = openSetup()
	case os.Args[1] == "kapat":
		err = shutdownAll()
	case os.Args[1] == "ac":
		err = startAll()
	case os.Args[1] == "kurtar":
		err = withLock(recoverAll)
	case os.Args[1] == "dogrula":
		err = withLock(verifyBackups)
	case os.Args[1] == "sifirla":
		err = reset()
	case os.Args[1] == "parola":
		err = setPassword()
	case len(os.Args) == 3 && os.Args[1] == "letsencrypt":
		err = setACME(os.Args[2])
	case len(os.Args) == 3 && os.Args[1] == "2fa":
		err = setTOTP(os.Args[2])
	case len(os.Args) == 4 && os.Args[1] == "db-parola":
		err = changeDBPassword(os.Args[2], os.Args[3])
	case len(os.Args) == 5 && os.Args[1] == "env":
		err = setEnv(os.Args[2], os.Args[3], os.Args[4])
	case len(os.Args) == 3 && os.Args[1] == "sistem-terminali":
		err = setHostTerminal(os.Args[2])
	case os.Args[1] == "liste":
		err = podman("ps", "-a", "--filter", "name=^kutu-")
	case len(os.Args) == 4 && os.Args[1] == "geri-yukle":
		err = restoreCommand(os.Args[2], os.Args[3])
	case len(os.Args) == 5 && os.Args[1] == "kopya":
		err = withLock(func() error { return copyRestore(os.Args[2], os.Args[3], os.Args[4]) })
	case len(os.Args) == 9 && os.Args[1] == "ayarla":
		err = withLock(func() error {
			return configure(os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6], os.Args[7], os.Args[8])
		})
	case len(os.Args) == 3 && os.Args[1] == "dis-hedef":
		err = withLock(func() error { return setOffsite(os.Args[2]) })
	case len(os.Args) == 3 && os.Args[1] == "ice-aktar":
		err = withLock(func() error { return importRepo(os.Args[2]) })
	case len(os.Args) == 2 && os.Args[1] == "anahtar":
		var b []byte
		if b, err = os.ReadFile(repoPass); err == nil {
			fmt.Println(string(b))
		}
	case len(os.Args) >= 5 && len(os.Args) <= 7 && os.Args[1] == "klasor":
		err = withLock(func() error {
			defer clearStep(os.Args[2])
			return setFolders(os.Args[2], os.Args[3], os.Args[4], slices.Contains(os.Args[5:], "izin"), slices.Contains(os.Args[5:], "riskli"))
		})
	case len(os.Args) == 7 && os.Args[1] == "kaynak":
		err = withLock(func() error {
			defer clearStep(os.Args[2])
			return setResources(os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6])
		})
	case len(os.Args) >= 4 && len(os.Args) <= 6 && os.Args[1] == "guncelle":
		err = updateCommand(os.Args[2:])
	case len(os.Args) == 4 && os.Args[1] == "yukle":
		err = upload(os.Args[2], os.Args[3])
	case len(os.Args) == 5 && os.Args[1] == "yukle":
		err = upload(os.Args[2], os.Args[3], os.Args[4])
	case len(os.Args) == 3 && os.Args[1] == "disa-aktar":
		err = withLock(func() error { return export(os.Args[2]) })
	case len(os.Args) == 3 && os.Args[1] == "kalinti-sil":
		err = withLock(func() error { return removeLeftover(os.Args[2]) })
	case len(os.Args) == 3:
		err = command(os.Args[1], os.Args[2])
	default:
		err = fmt.Errorf("kullanım: kutud parola|yukle|guncelle|baslat|durdur|log|sil|yayinla|vazgec|geri|yedekle|yedekler|geri-yukle|kopya|dis-hedef|ice-aktar|anahtar|ayarla|liste")
	}
	if report(os.Args[1:], err) {
		if err != nil {
			os.Exit(1)
		}
		return
	}
	if err != nil {
		log.Fatal(err)
	}
}

func withLock(f func() error) error {
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	return f()
}
