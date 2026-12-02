package main

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"lanbox/internal/app"
)

// probeLanbox 请求 baseURL/api/healthz，只有当对方自报 name=="lanbox" 时返回 true。
// 跳过证书校验：本机自签证书场景需要。
func probeLanbox(baseURL string, timeout time.Duration) bool {
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // 自签证书
		},
	}
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/api/healthz")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var got struct {
		OK   bool   `json:"ok"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		return false
	}
	return got.OK && got.Name == "lanbox"
}

// loopbackURL 返回回环访问地址（Info.Addrs 的第一项恒为 127.0.0.1）。
func loopbackURL(info app.Info) string {
	if len(info.Addrs) == 0 {
		return ""
	}
	return info.Addrs[0]
}
