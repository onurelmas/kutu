package main

import "testing"

func TestOpenPort(t *testing.T) {
	if !openPort(`{"80/tcp":[{"HostIp":"","HostPort":"8100"}]}`) || !openPort(`{"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"8100"}]}`) {
		t.Error("açık port görülmedi")
	}
	if openPort(`{"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"8100"}]}`) || openPort("{}") {
		t.Error("kapalı port açık sayıldı")
	}
}
