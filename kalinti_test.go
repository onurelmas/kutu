package main

import (
	"reflect"
	"testing"
)

func TestGroupLeftovers(t *testing.T) {
	got := groupLeftovers(
		[]string{"kutu-blog-db-0", "kutu-blog-web-0", "kutu-blog-test-web-0", "kutu-eski-web-0", "baska-birim"},
		map[string]bool{"blog-test": true},
		map[string][]string{
			"blog":      {"kutu-blog-db-0", "kutu-blog-web-0"},
			"blog-test": {"kutu-blog-test-web-0"},
		})
	want := []leftover{
		{"blog", []string{"kutu-blog-db-0", "kutu-blog-web-0"}},
		{"kutu-eski-web-0", []string{"kutu-eski-web-0"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("beklenen %v, gelen %v", want, got)
	}
}
