package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCPUSamplerCalculatesPercent(t *testing.T) {
	c := &cpuSampler{}
	now := time.Now()
	c.points = []cpuPoint{
		{wall: now.Add(-10 * time.Second), usage: 1_000_000},
		{wall: now, usage: 1_500_000}, // 10 秒内用了 0.5 秒 CPU → 5%
	}
	pct, _, ok := c.sampleCPU()
	if !ok || pct < 4.9 || pct > 5.1 {
		t.Fatalf("CPU 百分比异常: pct=%v ok=%v", pct, ok)
	}
}

func TestHandleHealthIncludesCPUFields(t *testing.T) {
	s := &server{started: time.Now().Add(-time.Minute), cpu: newCPUSampler()}
	// 预填两个采样点，确保第一次 /healthz 就有 cpu_percent
	now := time.Now()
	s.cpu.points = []cpuPoint{
		{wall: now.Add(-5 * time.Second), usage: 0},
		{wall: now, usage: 250_000}, // 5%
	}
	req := httptest.NewRequest("GET", "/healthz", nil)
	rec := httptest.NewRecorder()
	s.handleHealth(rec, req)

	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("解析 /healthz JSON 失败: %v", err)
	}
	if m["version"] != version {
		t.Fatalf("版本不一致: %v", m["version"])
	}
	if _, ok := m["cpu_percent"]; !ok {
		t.Fatalf("/healthz 缺少 cpu_percent: %v", m)
	}
	if _, ok := m["cpu_cores"]; !ok {
		t.Fatalf("/healthz 缺少 cpu_cores: %v", m)
	}
}
