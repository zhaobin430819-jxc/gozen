package httpclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync/atomic"
	"testing"
	"time"

	"gozen.com/framework/internal/config"
)

// 使用真实传输层，检查连接生命周期和已经交付给调用方的响应前缀。
func TestLoopback(t *testing.T) {
	var uploads, downloads atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "data") })
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	mux.HandleFunc("/chunked", func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush()
		io.WriteString(w, "123456789")
	})
	mux.HandleFunc("/partial", func(w http.ResponseWriter, _ *http.Request) {
		downloads.Add(1)
		w.Header().Set("Content-Length", "8")
		io.WriteString(w, "abc")
	})
	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		reader, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			return
		}
		part, err := reader.NextPart()
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := io.CopyN(io.Discard, part, 1024); err != nil {
			t.Error(err)
			return
		}
		uploads.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client := New(config.HTTPClient{BaseURL: server.URL, MaxResponseBytes: 8, Timeout: 3 * time.Second, Retries: 2}, slog.Default())
	defer client.Close()
	t.Run("慢响应体", func(t *testing.T) {
		slow := New(config.HTTPClient{BaseURL: server.URL, MaxResponseBytes: 8, Timeout: 300 * time.Millisecond}, slog.Default())
		defer slow.Close()
		if err := slow.Download(t.Context(), "/slow", nil, io.Discard); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	})
	t.Run("未知长度超限", func(t *testing.T) {
		var buf bytes.Buffer
		if err := client.Download(t.Context(), "/chunked", nil, &buf); !errors.Is(err, ErrTooLarge) || buf.String() != "12345678" {
			t.Fatal(buf.String(), err)
		}
	})
	t.Run("部分下载不重放", func(t *testing.T) {
		var buf bytes.Buffer
		if err := client.Download(t.Context(), "/partial", nil, &buf); !errors.Is(err, io.ErrUnexpectedEOF) || buf.String() != "abc" || downloads.Load() != 1 {
			t.Fatal(buf.String(), downloads.Load(), err)
		}
	})
	t.Run("服务端中断文件上传", func(t *testing.T) {
		file := File{Field: "doc", Name: "large.bin", Reader: bytes.NewReader(make([]byte, 8<<20))}
		err := client.Multipart(t.Context(), "/upload", nil, nil, []File{file}, nil)
		if err == nil || errors.Is(err, context.DeadlineExceeded) || uploads.Load() != 1 {
			t.Fatal(uploads.Load(), err)
		}
	})
	t.Run("故障后恢复并复用连接", func(t *testing.T) {
		for i := range 2 {
			var reused atomic.Bool
			ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { reused.Store(info.Reused) }})
			var buf bytes.Buffer
			if err := client.Download(ctx, "/ok", nil, &buf); err != nil || buf.String() != "data" {
				t.Fatal(buf.String(), err)
			}
			if i == 1 && !reused.Load() {
				t.Fatal("读完响应后未复用连接")
			}
		}
	})
}
