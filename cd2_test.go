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
	cd2TestEpID     = "ep-cd2-1"
	cd2TestSeriesID = "series-cd2-1"
	cd2TestRoot     = "/CloudNAS/CloudDrive"
	cd2TestPath     = "/CloudNAS/CloudDrive/115/影视库(Sa)/01-Video/综艺/测试 (2026)/Season 1/测试.S01E05.2160p.mkv"
)

func cd2TestOldSource() mediaSource {
	return testScanSource(100, cd2TestPath, true)
}

func cd2TestNewSource() mediaSource {
	m := testScanSource(200, cd2TestPath, true)
	m.MediaStreams[0].VideoRange = "SDR"
	return m
}

func cd2TestItem(id, seriesID, name string, src mediaSource) scanItem {
	return scanItem{
		ID:                id,
		Name:              name,
		Type:              "Episode",
		SeriesID:          seriesID,
		SeriesName:        "测试剧",
		ParentIndexNumber: 1,
		IndexNumber:       5,
		MediaSources:      []mediaSource{src},
	}
}

// newCD2FixtureWithPre 模拟 NovaEmby：强制刷新前返回旧媒体信息（preComplete=false 时为缺失状态），
// 刷新后返回新文件的完整媒体信息。
func newCD2FixtureWithPre(t *testing.T, preComplete bool) (*httptest.Server, *atomic.Int32, *atomic.Bool) {
	t.Helper()
	var ready atomic.Bool
	var refreshCalls atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("/Items", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		switch q.Get("Ids") {
		case cd2TestEpID:
			src := cd2TestOldSource()
			if !preComplete {
				src = testScanSource(100, cd2TestPath, false)
			}
			if ready.Load() {
				src = cd2TestNewSource()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items":            []scanItem{cd2TestItem(cd2TestEpID, cd2TestSeriesID, "第 5 集", src)},
				"TotalRecordCount": 1,
			})
		case cd2TestSeriesID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []scanItem{{
					ID:              cd2TestSeriesID,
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
	mux.HandleFunc("/api/v1/admin/metadata/items/"+cd2TestEpID+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("X-Emby-Token") != "test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var body struct {
			Metadata  string `json:"metadata"`
			Images    string `json:"images"`
			MediaInfo string `json:"mediaInfo"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		if body.Metadata != "none" || body.Images != "none" || body.MediaInfo != "full" {
			http.Error(w, "unexpected refresh options", http.StatusBadRequest)
			return
		}
		refreshCalls.Add(1)
		ready.Store(true)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"queued":true,"warnings":[]}`))
	})

	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, &refreshCalls, &ready
}

// newCD2Fixture 是“刷新前旧媒体信息完整”的 fixture。
func newCD2Fixture(t *testing.T) (*httptest.Server, *atomic.Int32, *atomic.Bool) {
	return newCD2FixtureWithPre(t, true)
}

func newCD2TestServer(ts *httptest.Server, old scanEntry) *server {
	cfg := config{NovaURL: ts.URL, NovaKey: "test-key", DryRun: true, CD2Root: cd2TestRoot}
	return &server{
		cfg:         cfg,
		tg:          &notifier{cfg: cfg, client: ts.Client()},
		scan:        &scanStore{entries: map[string]scanEntry{cd2TestEpID: old}},
		mediaClient: ts.Client(),
	}
}

func captureTestLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

func TestFindTrackedItemByCD2Path(t *testing.T) {
	old := testScanEntry([]mediaSource{cd2TestOldSource()})
	entries := map[string]scanEntry{cd2TestEpID: old}
	variants := []string{
		cd2TestPath,
		"/115/影视库(Sa)/01-Video/综艺/测试 (2026)/Season 1/测试.S01E05.2160p.mkv",
	}
	for _, raw := range variants {
		id, got, ok := findTrackedItemByCD2Path(entries, raw, cd2TestRoot)
		if !ok || id != cd2TestEpID || got.PH != old.PH {
			t.Fatalf("path %q: got id=%q ok=%v ph=%x，期望命中 %s", raw, id, ok, got.PH, cd2TestEpID)
		}
	}
	if _, _, ok := findTrackedItemByCD2Path(entries, "/CloudNAS/CloudDrive/115/other.mkv", cd2TestRoot); ok {
		t.Fatal("未跟踪的路径不应命中")
	}
}

func TestCD2ChangedPath(t *testing.T) {
	dir := cd2WebhookChange{Action: "create", IsDir: "true", SourceFile: cd2TestPath}
	if _, ok := cd2ChangedPath(dir); ok {
		t.Fatal("目录事件不应处理")
	}
	del := cd2WebhookChange{Action: "delete", IsDir: "false", SourceFile: cd2TestPath}
	if _, ok := cd2ChangedPath(del); ok {
		t.Fatal("delete 事件不应处理")
	}
	ren := cd2WebhookChange{Action: "rename", IsDir: "false", SourceFile: "/115/tmp.mkv", DestinationFile: cd2TestPath}
	if got, ok := cd2ChangedPath(ren); !ok || got != cd2TestPath {
		t.Fatalf("rename 应取目标文件: %q ok=%v", got, ok)
	}
	if !isMediaFilePath(cd2TestPath) || isMediaFilePath("/115/a/foo.nfo") {
		t.Fatal("媒体扩展名过滤不正确")
	}
}

func TestHandleCD2WebhookQueuesMediaChanges(t *testing.T) {
	s := &server{cfg: config{AuthToken: "secret"}, cd2Queue: make(chan string, 4)}
	_ = captureTestLog(t)
	body := `{"data":[
		{"action":"create","is_dir":"false","source_file":"/115/影视库(Sa)/01-Video/a.mkv","destination_file":""},
		{"action":"create","is_dir":"true","source_file":"/115/影视库(Sa)/01-Video","destination_file":""},
		{"action":"create","is_dir":"false","source_file":"/115/影视库(Sa)/01-Video/a.nfo","destination_file":""}
	]}`
	req := httptest.NewRequest(http.MethodPost, "/cd2-webhook?token=secret", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleCD2Webhook(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d，期望 202 (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		Queued  int `json:"queued"`
		Ignored int `json:"ignored"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Queued != 1 || resp.Ignored != 2 {
		t.Fatalf("queued=%d ignored=%d，期望 1/2", resp.Queued, resp.Ignored)
	}
	select {
	case p := <-s.cd2Queue:
		if p != "/115/影视库(Sa)/01-Video/a.mkv" {
			t.Fatalf("queued path = %q", p)
		}
	default:
		t.Fatal("媒体文件变动没有入队")
	}

	req2 := httptest.NewRequest(http.MethodPost, "/cd2-webhook", strings.NewReader(body))
	rec2 := httptest.NewRecorder()
	s.handleCD2Webhook(rec2, req2)
	if rec2.Code != http.StatusUnauthorized {
		t.Fatalf("缺少 token 时 status = %d，期望 401", rec2.Code)
	}
}

func TestProcessCD2ItemForcesRefreshAndNotifies(t *testing.T) {
	ts, refreshCalls, _ := newCD2Fixture(t)
	old := testScanEntry([]mediaSource{cd2TestOldSource()})
	s := newCD2TestServer(ts, old)
	logs := captureTestLog(t)

	s.processCD2Item(cd2TestEpID)

	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("强制刷新调用次数 = %d，期望 1", got)
	}
	entry := s.scan.entries[cd2TestEpID]
	if entry.Size != 200 || entry.Q != "2160p SDR H265" {
		t.Fatalf("强制刷新后状态未更新: %+v", entry)
	}
	out := logs.String()
	if !strings.Contains(out, "旧画质：2160p HDR10 H265") ||
		!strings.Contains(out, "新画质：2160p SDR H265") ||
		!strings.Contains(out, "大小：100 B → 200 B") {
		t.Fatalf("没有发出完整的新旧画质/大小卡片，日志:\n%s", out)
	}
	if !strings.Contains(out, "强制刷新") {
		t.Fatalf("日志缺少强制刷新记录:\n%s", out)
	}
}

func TestProcessCD2ItemUsesLiveOldInfoWhenBaselineIncomplete(t *testing.T) {
	ts, refreshCalls, _ := newCD2Fixture(t)
	old := testScanEntry([]mediaSource{testScanSource(100, cd2TestPath, false)}) // Q=""，缺媒体信息
	if old.Q != "" {
		t.Fatalf("测试基线应不完整，Q=%q", old.Q)
	}
	s := newCD2TestServer(ts, old)
	logs := captureTestLog(t)

	s.processCD2Item(cd2TestEpID)

	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("状态基线不完整、实时旧信息完整时应强制刷新，调用次数 = %d", got)
	}
	entry := s.scan.entries[cd2TestEpID]
	if entry.Size != 200 || entry.Q != "2160p SDR H265" {
		t.Fatalf("刷新后状态未更新: %+v", entry)
	}
	out := logs.String()
	if !strings.Contains(out, "使用 NovaEmby 刷新前的实时信息作为旧基线") ||
		!strings.Contains(out, "旧画质：2160p HDR10 H265") ||
		!strings.Contains(out, "新画质：2160p SDR H265") {
		t.Fatalf("没有用实时旧信息发出完整卡片，日志:\n%s", out)
	}
}

func TestProcessCD2ItemBuildsBaselineWhenAllOldInfoMissing(t *testing.T) {
	ts, refreshCalls, _ := newCD2FixtureWithPre(t, false)
	old := testScanEntry([]mediaSource{testScanSource(100, cd2TestPath, false)})
	if old.Q != "" {
		t.Fatalf("测试基线应不完整，Q=%q", old.Q)
	}
	s := newCD2TestServer(ts, old)
	logs := captureTestLog(t)

	s.processCD2Item(cd2TestEpID)

	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("实时旧信息也不完整时仍应强制刷新，调用次数 = %d", got)
	}
	entry := s.scan.entries[cd2TestEpID]
	if entry.Size != 200 || entry.Q != "2160p SDR H265" {
		t.Fatalf("强制刷新后基线未建立: %+v", entry)
	}
	out := logs.String()
	if !strings.Contains(out, "旧基线不完整，已建立基线（不通知）") {
		t.Fatalf("日志缺少静默建立基线的记录:\n%s", out)
	}
	if strings.Contains(out, "[sent]") || strings.Contains(out, "旧画质") {
		t.Fatalf("没有旧基线时不应发送洗版卡片，日志:\n%s", out)
	}
}
