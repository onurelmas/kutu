package main

import "testing"

func TestLimitsInput(t *testing.T) {
	r, c, w, err := parseLimits("2G", "1,5", "500", 4096, 4)
	if err != nil || r != "2g" || c != 1.5 || w != 500 {
		t.Error(r, c, w, err)
	}
	for _, bad := range [][3]string{{"10m", "", ""}, {"8g", "", ""}, {"", "9", ""}, {"", "NaN", ""}, {"", "", "-1"}, {"x", "", ""}} {
		if _, _, _, err := parseLimits(bad[0], bad[1], bad[2], 4096, 4); err == nil {
			t.Error("kabul edildi:", bad)
		}
	}
}
