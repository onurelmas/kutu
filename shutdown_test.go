package main

import "testing"

func TestStopOrder(t *testing.T) {
	l := stopOrder([]App{{Name: "db"}, {Name: "web", Services: []Service{{Links: []string{"db"}}}}})
	if l[0].Name != "web" {
		t.Error("bağlanan uygulama önce durmalı")
	}
}
