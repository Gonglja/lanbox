package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbeLanboxHit(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/healthz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"name":"lanbox"}`))
	}))
	defer srv.Close()

	if !probeLanbox(srv.URL, time.Second) {
		t.Fatal("应识别为 lanbox 实例")
	}
}

func TestProbeLanboxRejectsOtherService(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"name":"other"}`))
	}))
	defer srv.Close()

	if probeLanbox(srv.URL, time.Second) {
		t.Fatal("name 不是 lanbox 时不应命中")
	}
}

func TestProbeLanboxHandles404AndClosed(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	if probeLanbox(srv.URL, time.Second) {
		t.Fatal("404 不应命中")
	}
	url := srv.URL
	srv.Close()
	if probeLanbox(url, 200*time.Millisecond) {
		t.Fatal("连接不上不应命中")
	}
}
