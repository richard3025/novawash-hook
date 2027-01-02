package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFillBaselineUsesCompletedLiveInfo(t *testing.T) {
	ts, refreshCalls, _ := newCD2Fixture(t) // 刷新前 NovaEmby 已有完整媒体信息
	old := testScanEntry([]mediaSource{testScanSource(100, cd2TestPath, false)})
	s := newCD2TestServer(ts, old)
	logs := captureTestLog(t)

	s.fillBaseline(cd2TestEpID)

	if got := refreshCalls.Load(); got != 0 {
		t.Fatalf("媒体信息已就绪时不应强制刷新，调用次数 = %d", got)
	}
	entry := s.scan.entries[cd2TestEpID]
	if entry.Q != "2160p HDR10 H265" || entry.Size != 100 {
		t.Fatalf("基线未从 NovaEmby 实时信息补齐: %+v", entry)
	}
	out := logs.String()
	if !strings.Contains(out, "[baseline]") || !strings.Contains(out, "基线已补齐") {
		t.Fatalf("日志缺少基线补齐记录:\n%s", out)
	}
	if strings.Contains(out, "[sent]") || strings.Contains(out, "旧画质") {
		t.Fatalf("补齐基线不应发洗版通知，日志:\n%s", out)
	}
}

func TestFillBaselineForcesRefreshWhenLiveMissing(t *testing.T) {
	ts, refreshCalls, _ := newCD2FixtureWithPre(t, false)
	old := testScanEntry([]mediaSource{testScanSource(100, cd2TestPath, false)})
	s := newCD2TestServer(ts, old)
	logs := captureTestLog(t)

	s.fillBaseline(cd2TestEpID)

	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("媒体信息未就绪时应强制刷新一次，调用次数 = %d", got)
	}
	entry := s.scan.entries[cd2TestEpID]
	if entry.Size != 200 || entry.Q != "2160p SDR H265" {
		t.Fatalf("强制刷新后基线未补齐: %+v", entry)
	}
	out := logs.String()
	if !strings.Contains(out, "基线已补齐（强制刷新）") {
		t.Fatalf("日志缺少强制刷新补齐记录:\n%s", out)
	}
	if strings.Contains(out, "[sent]") || strings.Contains(out, "旧画质") {
		t.Fatalf("补齐基线不应发洗版通知，日志:\n%s", out)
	}
}

// TestProcessScanSchedulesBaselineFill 验证新条目在 scan_completed 时基线不完整，
// 会自动安排延迟补齐任务并最终把状态补成完整媒体信息。
func TestProcessScanSchedulesBaselineFill(t *testing.T) {
	oldDelay := baselineCheckDelay
	baselineCheckDelay = 20 * time.Millisecond
	defer func() { baselineCheckDelay = oldDelay }()

	var ready atomic.Bool
	var refreshCalls atomic.Int32
	incomplete := testScanSource(100, cd2TestPath, false)

	mux := http.NewServeMux()
	mux.HandleFunc("/Items", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case q.Get("ParentId") != "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items":            []scanItem{cd2TestItem(cd2TestEpID, cd2TestSeriesID, "第 5 集", incomplete)},
				"TotalRecordCount": 1,
			})
		case q.Get("Ids") == cd2TestEpID:
			src := incomplete
			if ready.Load() {
				src = cd2TestNewSource()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items":            []scanItem{cd2TestItem(cd2TestEpID, cd2TestSeriesID, "第 5 集", src)},
				"TotalRecordCount": 1,
			})
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/api/v1/admin/metadata/items/"+cd2TestEpID+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		ready.Store(true)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"queued":true,"warnings":[]}`))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	cfg := config{NovaURL: ts.URL, NovaKey: "test-key", DryRun: true, ScanSyncMediaInfo: true}
	s := &server{
		cfg:         cfg,
		tg:          &notifier{cfg: cfg, client: ts.Client()},
		scan:        &scanStore{entries: map[string]scanEntry{}},
		mediaClient: ts.Client(),
		fillSem:     make(chan struct{}, 1),
	}

	s.processScan("50791", "测试库")

	deadline := time.Now().Add(2 * time.Second)
	var got scanEntry
	var ok bool
	for time.Now().Before(deadline) {
		s.scanMu.Lock()
		got, ok = s.scan.entries[cd2TestEpID]
		s.scanMu.Unlock()
		if ok && got.Q != "" && got.Size > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !ok || got.Q != "2160p SDR H265" || got.Size != 200 {
		t.Fatalf("新条目基线未自动补齐: ok=%v entry=%+v", ok, got)
	}
	if n := refreshCalls.Load(); n != 1 {
		t.Fatalf("基线补齐应强制刷新一次，实际调用 %d 次", n)
	}
	// 留一点时间让补齐任务写完日志，避免测试结束时后台 goroutine 写日志。
	time.Sleep(30 * time.Millisecond)
}
