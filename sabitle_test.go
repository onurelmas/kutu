package main

import "testing"

func TestPinFrom(t *testing.T) {
	got, err := pinFrom("FROM a:1 AS build\nRUN x\nfrom build\nFROM scratch\nFROM $IMG\nFROM b@sha256:1", func(r string) (string, error) {
		return r + "@sha256:x", nil
	})
	want := "FROM a:1@sha256:x AS build\nRUN x\nfrom build\nFROM scratch\nFROM $IMG\nFROM b@sha256:1"
	if err != nil || got != want {
		t.Fatalf("%q %v", got, err)
	}
}

func TestCrossed(t *testing.T) {
	alarmOn = map[string]bool{}
	for i, c := range []struct {
		value float64
		want  bool
	}{{50, false}, {95, true}, {99, false}, {85, false}, {70, true}} {
		if crossed("x", c.value) != c.want {
			t.Fatal(i)
		}
	}
}
