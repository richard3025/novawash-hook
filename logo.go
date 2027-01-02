package main

// 项目 Logo（矢量 SVG）
//
// 设计含义：
//   - 深靛蓝 → 紫罗兰渐变圆角底：与仪表盘配色一致
//   - 外侧环形双向箭头：洗版 = 旧版本被替换/循环更新
//   - 中央向上箭头：升级至更高画质
//
// 同一 SVG 既内嵌在 /logs 侧栏，也通过 /logo.svg 提供给 favicon 与外部引用，
// 仓库根目录的 logo.svg 供 README / GitHub 展示。

import "net/http"

const logoSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128" width="128" height="128" role="img" aria-label="novawash-hook logo">
  <defs>
    <linearGradient id="nwBg" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%" stop-color="#4f46e5"/>
      <stop offset="55%" stop-color="#6d28d9"/>
      <stop offset="100%" stop-color="#8b5cf6"/>
    </linearGradient>
    <linearGradient id="nwRing" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%" stop-color="#67e8f9"/>
      <stop offset="100%" stop-color="#a5b4fc"/>
    </linearGradient>
    <linearGradient id="nwArrow" x1="0" y1="1" x2="0" y2="0">
      <stop offset="0%" stop-color="#c4b5fd"/>
      <stop offset="100%" stop-color="#ffffff"/>
    </linearGradient>
  </defs>
  <rect x="6" y="6" width="116" height="116" rx="28" fill="url(#nwBg)"/>
  <rect x="6.75" y="6.75" width="114.5" height="114.5" rx="27.25" fill="none" stroke="#ffffff" stroke-opacity="0.18" stroke-width="1.5"/>
  <!-- 外环：循环替换 -->
  <path d="M 34 49 A 31 31 0 0 1 92 44" fill="none" stroke="url(#nwRing)" stroke-width="8" stroke-linecap="round"/>
  <path d="M 82 35 L 94 43 L 83 52" fill="none" stroke="url(#nwRing)" stroke-width="7.5" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M 94 79 A 31 31 0 0 1 36 84" fill="none" stroke="url(#nwRing)" stroke-width="8" stroke-linecap="round"/>
  <path d="M 46 93 L 34 85 L 45 76" fill="none" stroke="url(#nwRing)" stroke-width="7.5" stroke-linecap="round" stroke-linejoin="round"/>
  <!-- 中央：向上升级 -->
  <path d="M 64 84 V 47" stroke="url(#nwArrow)" stroke-width="10" stroke-linecap="round"/>
  <path d="M 51 59 L 64 45 L 77 59" fill="none" stroke="url(#nwArrow)" stroke-width="10" stroke-linecap="round" stroke-linejoin="round"/>
</svg>
`

func (s *server) handleLogo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(logoSVG))
}
