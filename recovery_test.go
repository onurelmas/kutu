package main

import "testing"

func TestRecovery(t *testing.T) {
	recoveryFile, logFile = t.TempDir()+"/k", t.TempDir()+"/log"
	codes, err := newRecovery()
	if err != nil || len(codes) != 8 {
		t.Fatal(err)
	}
	if useRecovery("yanlis") || !useRecovery(codes[0]) || useRecovery(codes[0]) || len(recoveryList()) != 7 {
		t.Error("kod bir kez geçmeli")
	}
}
