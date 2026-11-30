package app

import (
	"testing"

	"lanbox/internal/config"
)

func TestTXTForPlainPort(t *testing.T) {
	cfg := config.Defaults()
	cfg.MDNS.Hostname = "lanbox"
	cfg.MDNS.Instance = "书房"

	txt := txtFor(cfg, 0, "abc")
	if _, ok := txt["http"]; ok {
		t.Fatalf("未启用明文端口时不应有 http 键: %v", txt)
	}
	if txt["tls"] != "1" || txt["name"] != "书房" || txt["fp"] != "abc" {
		t.Fatalf("TXT 基线不对: %v", txt)
	}

	txt = txtFor(cfg, 10726, "")
	if txt["http"] != "10726" {
		t.Fatalf("应带明文端口: %v", txt)
	}
	if _, ok := txt["fp"]; ok {
		t.Fatalf("指纹为空时不应有 fp 键: %v", txt)
	}
}
