package main

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleLogoServesEmbeddedPNG(t *testing.T) {
	s := &server{}
	req := httptest.NewRequest("GET", "/logo.png", nil)
	rec := httptest.NewRecorder()
	s.handleLogo(rec, req)

	if rec.Code != 200 {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("返回内容不是 PNG")
	}
}
