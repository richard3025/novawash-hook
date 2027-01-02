package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type rewriteTransport struct {
	target string
	rt     http.RoundTripper
}

func (t *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u, _ := url.Parse(t.target)
	c := req.Clone(req.Context())
	c.URL.Scheme = u.Scheme
	c.URL.Host = u.Host
	return t.rt.RoundTrip(c)
}

func TestSendPhotoRetriesOnEOFAndSucceeds(t *testing.T) {
	oldWaits := photoRetryWaits
	photoRetryWaits = []time.Duration{5 * time.Millisecond, 5 * time.Millisecond}
	defer func() { photoRetryWaits = oldWaits }()

	jpg := bytes.Repeat([]byte{0xFF, 0xD8, 0xAA}, 2000)
	var photoCalls, textCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/Items/") && strings.Contains(r.URL.Path, "/Images/"):
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpg)
		case strings.Contains(r.URL.Path, "/sendPhoto"):
			if photoCalls.Add(1) < 3 {
				if hj, ok := w.(http.Hijacker); ok {
					conn, _, err := hj.Hijack()
					if err == nil {
						_ = conn.Close()
						return
					}
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case strings.Contains(r.URL.Path, "/sendMessage"):
			textCalls.Add(1)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()

	n := &notifier{
		cfg:    config{BotToken: "tok", ChatID: "123", NovaURL: srv.URL, NovaKey: "k"},
		client: &http.Client{Transport: &rewriteTransport{target: srv.URL, rt: http.DefaultTransport}, Timeout: 5 * time.Second},
	}
	logs := captureTestLog(t)
	err := n.send(context.Background(), "洗版卡", "item-1")
	if err != nil {
		t.Fatalf("send 返回错误: %v", err)
	}
	if got := photoCalls.Load(); got != 3 {
		t.Fatalf("sendPhoto 应尝试 3 次，实际 %d 次", got)
	}
	if got := textCalls.Load(); got != 0 {
		t.Fatalf("sendPhoto 第 3 次成功，不应降级为文字（sendMessage 调用 %d 次）", got)
	}
	if !strings.Contains(logs.String(), "sendPhoto 第 3 次尝试成功") {
		t.Fatalf("日志应包含第 3 次尝试成功记录:\n%s", logs.String())
	}
}

func TestSendPhotoPermanentFailureFallsBackToTextFast(t *testing.T) {
	oldWaits := photoRetryWaits
	photoRetryWaits = []time.Duration{5 * time.Millisecond, 5 * time.Millisecond}
	defer func() { photoRetryWaits = oldWaits }()

	jpg := bytes.Repeat([]byte{0xFF, 0xD8}, 2000)
	var photoCalls, textCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/Items/") && strings.Contains(r.URL.Path, "/Images/"):
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpg)
		case strings.Contains(r.URL.Path, "/sendPhoto"):
			photoCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"description":"Bad Request: PHOTO_INVALID_DIMENSIONS"}`))
		case strings.Contains(r.URL.Path, "/sendMessage"):
			textCalls.Add(1)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()

	n := &notifier{
		cfg:    config{BotToken: "tok", ChatID: "123", NovaURL: srv.URL, NovaKey: "k"},
		client: &http.Client{Transport: &rewriteTransport{target: srv.URL, rt: http.DefaultTransport}, Timeout: 5 * time.Second},
	}
	_ = captureTestLog(t)
	if err := n.send(context.Background(), "洗版卡", "item-1"); err != nil {
		t.Fatalf("降级文字发送应成功: %v", err)
	}
	if photoCalls.Load() != 1 || textCalls.Load() != 1 {
		t.Fatalf("永久错误应只试 1 次 sendPhoto 就降级文字: photo=%d text=%d", photoCalls.Load(), textCalls.Load())
	}
}
