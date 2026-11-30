//go:build windows

package main

import (
	"net"
	"testing"

	"lanbox/internal/mdns"
)

func TestPickPlainURL(t *testing.T) {
	s := mdns.Service{
		Addrs:    []net.IP{net.ParseIP("192.168.1.9")},
		Port:     10725,
		HTTPPort: 10726,
		TXT:      map[string]string{"http": "10726"},
	}
	if got := pickPlainURL(s); got != "http://192.168.1.9:10726" {
		t.Fatalf("明文地址不对: %q", got)
	}
	s.HTTPPort = 0
	if got := pickPlainURL(s); got != "" {
		t.Fatalf("未启用时应返回空，得到 %q", got)
	}
}
