package main

import "path/filepath"

// appChecks: uygulamaya özgü ek denetimler
func appChecks(a App) []finding {
	found, _, err := stripSecrets(filepath.Join(appsDir, a.Name))
	ok := err == nil && len(found) == 0
	detail := "tamam"
	if !ok {
		detail = "kutu.yaml içinde düz metin parola var"
	}
	return []finding{{a.Name + ": parolalar", ok, detail, "yeniden-kur", a.Name}}
}
