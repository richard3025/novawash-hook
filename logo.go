package main

// Washook 项目图标（用户提供的图标，裁掉白边后内嵌到二进制里）
//
// 同一份 PNG 同时用于 /logs 侧栏、favicon 与仓库 README；
// 仓库根目录的 logo.png 是 512x512 版本。

import (
	_ "embed"
	"net/http"
)

//go:embed logo.png
var logoPNG []byte

func (s *server) handleLogo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(logoPNG)
}
