package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	probeTestEpID     = "ep-probe-1"
	probeTestSeriesID = "series-probe-1"
)

func probeTestItem(id, seriesID string, src mediaSource) scanItem {
	return scanItem{
		ID:                id,
		Name:              "第 1 集",
		Type:              "Episode",
		SeriesID:          seriesID,
		SeriesName:        "测试剧",
		ParentIndexNumber: 1,
		IndexNumber:       1,
		MediaSources:      []mediaSource{src},
	}
}

// newProbeFixture 模拟 NovaEmby：
//   - 初始目录扫描能看到新文件的 Size，但 MediaStreams 为空；
//   - 调 SyncMediaInfo 成功后，再查条目就会返回完整的媒体流信息。
func newProbeFixture(t *testing.T, syncStatus int) (*httptest.Server, *atomic.Int32, *atomic.Bool) {
	t.Helper()
	newNoStreams := testScanSource(200, "/a/b.mkv", false)
	newFull := testScanSource(200, "/a/b.mkv", true)
	newFull.MediaStreams[0].VideoRange = "SDR"

	var ready atomic.Bool
	var probeCalls atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("/Items", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case q.Get("ParentId") != "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items":            []scanItem{probeTestItem(probeTestEpID, probeTestSeriesID, newNoStreams)},
				"TotalRecordCount": 1,
			})
		case q.Get("Ids") == probeTestEpID:
			src := newNoStreams
			if ready.Load() {
				src = newFull
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items":            []scanItem{probeTestItem(probeTestEpID, probeTestSeriesID, src)},
				"TotalRecordCount": 1,
			})
		case q.Get("Ids") == probeTestSeriesID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []scanItem{{
					ID:              probeTestSeriesID,
					Name:            "测试剧",
					Type:            "Series",
					CommunityRating: 8.0,
					ProviderIDs:     map[string]string{"Tmdb": "12345"},
				}},
				"TotalRecordCount": 1,
			})
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/Items/"+probeTestEpID+"/SyncMediaInfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		probeCalls.Add(1)
		if r.Header.Get("X-Emby-Token") != "test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if syncStatus != http.StatusOK {
			http.Error(w, "probe failed", syncStatus)
			return
		}
		ready.Store(true)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})

	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, &probeCalls, &ready
}

func newProbeTestServer(ts *httptest.Server, old scanEntry) *server {
	cfg := config{NovaURL: ts.URL, NovaKey: "test-key", DryRun: true, ScanSyncMediaInfo: true}
	return &server{
		cfg:         cfg,
		tg:          &notifier{cfg: cfg, client: ts.Client()},
		scan:        &scanStore{entries: map[string]scanEntry{probeTestEpID: old}},
		mediaClient: ts.Client(),
	}
}

func TestProcessScanProbesDeferredOverwrite(t *testing.T) {
	ts, probeCalls, _ := newProbeFixture(t, http.StatusOK)
	old := testScanEntry([]mediaSource{testScanSource(100, "/a/b.mkv", true)})
	s := newProbeTestServer(ts, old)

	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(prev)

	s.processScan("50791", "测试库")

	if got := probeCalls.Load(); got != 1 {
		t.Fatalf("SyncMediaInfo 调用次数 = %d，期望 1", got)
	}
	entry := s.scan.entries[probeTestEpID]
	if entry.Size != 200 || entry.Q != "2160p SDR H265" {
		t.Fatalf("探测成功后状态未更新: %+v", entry)
	}
	out := logs.String()
	if !strings.Contains(out, "旧画质：2160p HDR10 H265") ||
		!strings.Contains(out, "新画质：2160p SDR H265") ||
		!strings.Contains(out, "大小：100 B → 200 B") {
		t.Fatalf("没有发出完整的新旧画质/大小卡片，日志:\n%s", out)
	}
	if !strings.Contains(out, "按需媒体信息探测") {
		t.Fatalf("日志缺少按需探测记录:\n%s", out)
	}
}

func TestProcessScanProbeFailureKeepsBaseline(t *testing.T) {
	ts, probeCalls, _ := newProbeFixture(t, http.StatusInternalServerError)
	old := testScanEntry([]mediaSource{testScanSource(100, "/a/b.mkv", true)})
	s := newProbeTestServer(ts, old)

	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(prev)

	s.processScan("50791", "测试库")

	if got := probeCalls.Load(); got != 1 {
		t.Fatalf("SyncMediaInfo 调用次数 = %d，期望 1", got)
	}
	entry := s.scan.entries[probeTestEpID]
	if entry.Size != 100 || entry.Q != "2160p HDR10 H265" {
		t.Fatalf("探测失败后旧基线被改写: %+v", entry)
	}
	out := logs.String()
	if strings.Contains(out, "[sent]") || strings.Contains(out, "旧画质") {
		t.Fatalf("探测失败时不应发送洗版卡片，日志:\n%s", out)
	}
	if !strings.Contains(out, "按需媒体信息探测失败") {
		t.Fatalf("日志缺少探测失败记录:\n%s", out)
	}
}
