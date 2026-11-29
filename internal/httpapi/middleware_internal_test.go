package httpapi

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"lanbox/internal/config"
)

// readerFromRecorder 记录底层 ResponseWriter 是否被 io.Copy 走了 ReaderFrom 快路径。
type readerFromRecorder struct {
	http.ResponseWriter
	used bool
	body bytes.Buffer
}

func (r *readerFromRecorder) ReadFrom(src io.Reader) (int64, error) {
	r.used = true
	return r.body.ReadFrom(src)
}

// deadlineRecorder 只额外实现 SetWriteDeadline，用来验证 Unwrap 能穿透包装。
type deadlineRecorder struct {
	http.ResponseWriter
	called bool
}

func (d *deadlineRecorder) SetWriteDeadline(time.Time) error {
	d.called = true
	return nil
}

// TestLogWriterReadFromKeepsFastPath 锁住大附件下载的快路径。
// http.ServeContent 用 io.CopyN 下发文件；logWriter 若不实现 ReadFrom，
// io.Copy 会退化到 32KB 一块的通用拷贝，丢掉 sendfile / copy_file_range。
//
// 注意：源必须包成 io.LimitReader。*strings.Reader / *bytes.Buffer 自带 WriteTo，
// io.Copy 会优先走源的 WriteTo，就测不到目的端的 ReadFrom 了（ServeContent
// 正是用 io.CopyN，也就是 LimitReader，所以这里与真实路径一致）。
func TestLogWriterReadFromKeepsFastPath(t *testing.T) {
	rec := &readerFromRecorder{ResponseWriter: httptest.NewRecorder()}
	lw := &logWriter{ResponseWriter: rec}

	const payload = "hello lanbox"
	src := io.LimitReader(strings.NewReader(payload), int64(len(payload)))
	n, err := io.Copy(lw, src)
	if err != nil {
		t.Fatalf("io.Copy 失败: %v", err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("写入字节数 = %d，期望 %d", n, len(payload))
	}
	if !rec.used {
		t.Fatal("io.Copy 没走底层 ReadFrom：大附件下载会丢掉 sendfile 快路径")
	}
	if got := rec.body.String(); got != payload {
		t.Fatalf("底层收到 %q，期望 %q", got, payload)
	}
	if lw.size != int64(len(payload)) {
		t.Fatalf("访问日志记的 size = %d，期望 %d", lw.size, len(payload))
	}
}

// TestLogWriterReadFromFallsBack 保证底层没有 ReadFrom 时不会递归回自己。
func TestLogWriterReadFromFallsBack(t *testing.T) {
	rec := httptest.NewRecorder() // 不实现 io.ReaderFrom
	lw := &logWriter{ResponseWriter: rec}

	n, err := io.Copy(lw, strings.NewReader("abc"))
	if err != nil {
		t.Fatalf("io.Copy 失败: %v", err)
	}
	if n != 3 {
		t.Fatalf("写入字节数 = %d，期望 3", n)
	}
	if got := rec.Body.String(); got != "abc" {
		t.Fatalf("底层收到 %q，期望 %q", got, "abc")
	}
	if lw.size != 3 {
		t.Fatalf("访问日志记的 size = %d，期望 3", lw.size)
	}
}

// TestLogWriterUnwrap 保证 http.ResponseController 能穿透包装拿到底层能力。
func TestLogWriterUnwrap(t *testing.T) {
	rec := &deadlineRecorder{ResponseWriter: httptest.NewRecorder()}
	lw := &logWriter{ResponseWriter: rec}

	if got := lw.Unwrap(); got != http.ResponseWriter(rec) {
		t.Fatalf("Unwrap 返回的不是原始 ResponseWriter")
	}
	if err := http.NewResponseController(lw).SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("ResponseController 没能穿透包装: %v", err)
	}
	if !rec.called {
		t.Fatal("SetWriteDeadline 没到达底层 ResponseWriter")
	}
}

// TestServeHTTPUsesPrebuiltChain 锁住「中间件链只拼一次」。
// 之前 ServeHTTP 里每请求都 s.chain(s.mux) 一次，白分配 4 层闭包 + 一个 logWriter。
func TestServeHTTPUsesPrebuiltChain(t *testing.T) {
	s := New(Options{
		Cfg: config.Config{},
		Web: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html>lanbox</html>")}},
		Log: log.New(io.Discard, "", 0),
	})
	if s.handler == nil {
		t.Fatal("New 应该预构建 chain(mux)，否则每个请求都要重拼一遍中间件")
	}

	// 真实的 /api/healthz 要能走通（证明装配没问题）。
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/healthz 状态码 = %d，期望 200", rec.Code)
	}

	// 换成桩以后必须命中桩：如果 ServeHTTP 里又重建了 chain(mux)，桩会被绕过。
	var hits atomic.Int32
	s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/healthz", nil))
	if hits.Load() != 1 {
		t.Fatal("ServeHTTP 没走预构建的 s.handler：中间件链又在请求里重建了")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("桩没生效，状态码 = %d，期望 204", rec.Code)
	}
}
