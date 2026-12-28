package main

import "testing"

func TestSQLErrors(t *testing.T) {
	ok := "ERROR:  current user cannot be dropped\nERROR:  role \"postgres\" already exists\n"
	if len(sqlErrors(ok)) != 0 || len(sqlErrors(ok+"ERROR:  syntax error")) != 1 {
		t.Error("hata süzme")
	}
}
