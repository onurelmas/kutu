package main

import "fmt"

// Sunucu CPU ve RAM uyarısı: son 5 örneğin ortalaması %90'ı geçince bir kez bildirilir,
// %80'in altına inmeden yenisi gönderilmez.
const (
	alarmSamples = 5
	alarmHigh    = 90.0
	alarmLow     = 80.0
)

var alarmOn = map[string]bool{}

// crossed: durum değiştiyse true döner
func crossed(name string, value float64) bool {
	switch {
	case !alarmOn[name] && value >= alarmHigh:
		alarmOn[name] = true
		return true
	case alarmOn[name] && value < alarmLow:
		alarmOn[name] = false
		return true
	}
	return false
}

// alarm: yalnızca ölçüm döngüsünden çağrılır
func alarm(avg sample) {
	for _, m := range []struct {
		name  string
		value float64
	}{{"İşlemci", avg.CPU}, {"RAM", avg.RAM}} {
		if !crossed(m.name, m.value) {
			continue
		}
		state := "normale döndü"
		if alarmOn[m.name] {
			state = "yüksek"
		}
		go notifyNow(m.name+" kullanımı "+state, fmt.Sprintf("Son ölçümlerin ortalaması %%%.0f.", m.value))
	}
}
