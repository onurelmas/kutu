package main

import (
	"testing"
	"time"
)

func TestTasks(t *testing.T) {
	now := time.Date(2027, 1, 2, 4, 0, 0, 0, time.UTC)
	if !validWhen("5") || !validWhen("03:00") || validWhen("1") || validWhen("x") {
		t.Error("zaman denetimi")
	}
	daily := Task{When: "03:00", Last: now.Add(-24 * time.Hour)}
	if !taskDue(daily, now) || taskDue(Task{When: "03:00", Last: now}, now) || taskDue(Task{When: "15", Last: now.Add(-time.Minute)}, now) {
		t.Error("zamanı gelen görev")
	}
}
