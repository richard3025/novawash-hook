// Washook —— NovaEmby 洗版通知中继
//
// 接收 NovaEmby 的 library.version_changed Webhook，渲染成「已替换为更高画质」卡片，
// 用 Telegram 机器人推送到指定会话（可复用 Symedia 的 bot，让消息落在同一个会话里）。
//
// 只依赖 Go 标准库，静态编译后二进制约 6~8MB，运行内存 ~10MB。
package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// version 打到启动日志和 /healthz 里，方便确认容器里跑的是哪一版
const version = "v1.4.3"

// ---------------- 配置 ----------------

type config struct {
	BotToken          string
	ChatID            string
	ProxyURL          string
	NovaURL           string
	NovaKey           string
	Listen            string
	DryRun            bool
	Dedupe            time.Duration
	AuthToken         string
	Delay             time.Duration
	BatchMode         string
	SplitMax          int
	SkipNoCompare     bool
	ScanSyncMediaInfo bool
	CD2Root           string
	StateFile         string
}

func loadConfig() config {
	c := config{
		BotToken:          os.Getenv("BOT_TOKEN"),
		ChatID:            os.Getenv("CHAT_ID"),
		ProxyURL:          strings.TrimSpace(os.Getenv("PROXY")),
		NovaURL:           strings.TrimRight(strings.TrimSpace(os.Getenv("NOVA_URL")), "/"),
		NovaKey:           strings.TrimSpace(os.Getenv("NOVA_KEY")),
		Listen:            envOr("PORT", "8890"),
		DryRun:            isTrue(os.Getenv("DRY_RUN")),
		Dedupe:            time.Duration(envInt("DEDUPE_SECONDS", 60)) * time.Second,
		AuthToken:         strings.TrimSpace(os.Getenv("AUTH_TOKEN")),
		Delay:             time.Duration(envInt("DELAY_SECONDS", 0)) * time.Second,
		SkipNoCompare:     isTrue(os.Getenv("SKIP_NO_COMPARE")),
		BatchMode:         strings.ToLower(strings.TrimSpace(envOr("BATCH_MODE", "auto"))),
		SplitMax:          envInt("BATCH_SPLIT_MAX", 10),
		ScanSyncMediaInfo: envBool("SCAN_SYNC_MEDIAINFO", true),
		CD2Root:           strings.TrimRight(strings.TrimSpace(envOr("CD2_ROOT", "/CloudNAS/CloudDrive")), "/"),
		StateFile:         defaultStateFile(),
	}
	return c
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(k string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return def
	}
	return isTrue(v)
}

func isTrue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// ---------------- Webhook 载荷 ----------------

type payload struct {
	Title       string `json:"Title"`
	Description string `json:"Description"`
	Event       string `json:"Event"`
	Severity    string `json:"Severity"`
	Item        struct {
		ID              string            `json:"Id"`
		Name            string            `json:"Name"`
		Type            string            `json:"Type"`
		ProductionYear  int               `json:"ProductionYear"`
		CommunityRating float64           `json:"CommunityRating"`
		ImageTags       map[string]string `json:"ImageTags"`
		ProviderIDs     map[string]string `json:"ProviderIds"`
	} `json:"Item"`
	NovaEmby struct {
		Type     string `json:"Type"`
		Category string `json:"Category"`
	} `json:"NovaEmby"`
}

// ---------------- 日志缓冲 ----------------

// logBuffer 在内存里保留最近若干行日志，供 /logs 页面查看。
type logBuffer struct {
	mu    sync.Mutex
	lines []string
	max   int
}

func newLogBuffer(max int) *logBuffer {
	return &logBuffer{max: max}
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		if line == "" {
			continue
		}
		b.lines = append(b.lines, line)
	}
	if len(b.lines) > b.max {
		b.lines = b.lines[len(b.lines)-b.max:]
	}
	return len(p), nil
}

func (b *logBuffer) Tail(n int) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n <= 0 || n > len(b.lines) {
		n = len(b.lines)
	}
	out := make([]string, n)
	copy(out, b.lines[len(b.lines)-n:])
	return out
}

// ---------------- 去重 ----------------

type deduper struct {
	mu   sync.Mutex
	seen map[string]time.Time
	ttl  time.Duration
}

func newDeduper(ttl time.Duration) *deduper {
	return &deduper{seen: make(map[string]time.Time), ttl: ttl}
}

// Hit 返回 true 表示这个 key 在去重窗口内已经出现过。
func (d *deduper) Hit(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	for k, t := range d.seen {
		if now.Sub(t) > 2*time.Hour {
			delete(d.seen, k)
		}
	}
	if t, ok := d.seen[key]; ok && now.Sub(t) < d.ttl {
		return true
	}
	d.seen[key] = now
	return false
}

// ---------------- 渲染 ----------------

var (
	epRe   = regexp.MustCompile(`(?i)S(\d{1,2})\s*E(\d{1,3})`)
	resRe  = regexp.MustCompile(`(?i)(\d{3,4}p)`)
	hdr10p = regexp.MustCompile(`(?i)HDR10\+`)
	hdr10  = regexp.MustCompile(`(?i)HDR10`)
	hdrAny = regexp.MustCompile(`(?i)\bHDR\b`)
	dvAny  = regexp.MustCompile(`(?i)\bDV\b|dolby[. ]?vision`)
	fpsRe  = regexp.MustCompile(`(?i)(\d{2,3})\s*fps`)
	hevcRe = regexp.MustCompile(`(?i)H[.]?265|HEVC`)
	avcRe  = regexp.MustCompile(`(?i)H[.]?264|AVC`)
	sdrAny = regexp.MustCompile(`(?i)\bSDR\b`)
)

func qualityOf(name string) string {
	if name == "" {
		return ""
	}
	parts := []string{}

	if m := resRe.FindStringSubmatch(name); m != nil {
		parts = append(parts, strings.ToLower(m[1]))
	}
	if m := fpsRe.FindStringSubmatch(name); m != nil {
		parts = append(parts, m[1]+"fps")
	}
	switch {
	case hdr10p.MatchString(name):
		parts = append(parts, "HDR10+")
	case hdr10.MatchString(name):
		parts = append(parts, "HDR10")
	case hdrAny.MatchString(name):
		parts = append(parts, "HDR")
	case sdrAny.MatchString(name):
		parts = append(parts, "SDR")
	}
	if dvAny.MatchString(name) {
		parts = append(parts, "DV")
	}
	switch {
	case hevcRe.MatchString(name):
		parts = append(parts, "H265")
	case avcRe.MatchString(name):
		parts = append(parts, "H264")
	}
	return strings.Join(parts, " ")
}

func mediaTypeName(t string) string {
	switch strings.ToLower(t) {
	case "movie":
		return "电影"
	case "series":
		return "剧集"
	case "episode":
		return "剧集"
	}
	return "影视"
}

// splitArrow 拆出「旧 → 新」，兼容 →、->、=> 三种写法
func splitArrow(s string) (oldPart, newPart string, ok bool) {
	for _, sep := range []string{"→", "->", "=>"} {
		if i := strings.LastIndex(s, sep); i >= 0 {
			return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+len(sep):]), true
		}
	}
	return "", "", false
}

// epEntry 描述里的一行：分类 · SxxExx · 旧文件 → 新文件
type epEntry struct {
	season, ep int
	oldQ, newQ string
}

// parseDescription 逐行解析 Description，支持批量（一行一集）
func parseDescription(desc string) []epEntry {
	var out []epEntry
	for _, line := range strings.Split(desc, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e epEntry
		if m := epRe.FindStringSubmatch(line); m != nil {
			e.season, _ = strconv.Atoi(m[1])
			e.ep, _ = strconv.Atoi(m[2])
		}
		if oldPart, newPart, ok := splitArrow(line); ok {
			e.oldQ = qualityOf(oldPart)
			e.newQ = qualityOf(newPart)
		}
		if e.ep == 0 && e.oldQ == "" && e.newQ == "" {
			continue
		}
		out = append(out, e)
	}
	return out
}

// epRanges 把集号压成区间串，如 S01E05-E13、S01E16-E18
func epRanges(entries []epEntry) string {
	bySeason := map[int][]int{}
	for _, e := range entries {
		if e.ep > 0 {
			bySeason[e.season] = append(bySeason[e.season], e.ep)
		}
	}
	var seasons []int
	for s := range bySeason {
		seasons = append(seasons, s)
	}
	sort.Ints(seasons)

	var parts []string
	for _, s := range seasons {
		eps := bySeason[s]
		sort.Ints(eps)
		uniq := eps[:0]
		for i, v := range eps {
			if i == 0 || v != eps[i-1] {
				uniq = append(uniq, v)
			}
		}
		start, prev := uniq[0], uniq[0]
		for _, v := range uniq[1:] {
			if v == prev+1 {
				prev = v
				continue
			}
			parts = append(parts, rangeText(s, start, prev))
			start, prev = v, v
		}
		parts = append(parts, rangeText(s, start, prev))
	}
	return strings.Join(parts, "、")
}

func rangeText(season, start, end int) string {
	if start == end {
		return fmt.Sprintf("S%02dE%02d", season, start)
	}
	return fmt.Sprintf("S%02dE%02d-E%02d", season, start, end)
}

// qualitySummary 按「旧画质 → 新画质」分组，每组列出对应的集号
func qualitySummary(entries []epEntry) []string {
	order := []string{}
	groups := map[string][]epEntry{}
	for _, e := range entries {
		if e.oldQ == "" && e.newQ == "" {
			continue
		}
		oldQ, newQ := e.oldQ, e.newQ
		if oldQ == "" {
			oldQ = "未知"
		}
		if newQ == "" {
			newQ = "未知"
		}
		label := oldQ + " → " + newQ
		if _, ok := groups[label]; !ok {
			order = append(order, label)
		}
		groups[label] = append(groups[label], e)
	}
	if len(order) == 0 {
		return nil
	}
	if len(order) == 1 {
		return []string{"📊 画质：" + order[0]}
	}

	out := []string{"📊 画质："}
	limit := 6
	for i, label := range order {
		if i >= limit {
			out = append(out, fmt.Sprintf("   • …另有 %d 种", len(order)-limit))
			break
		}
		detail := epRanges(groups[label])
		// 集号太分散（比如隔集洗版）就改回数量，避免卡片过长
		if detail == "" || strings.Count(detail, "、")+1 > 5 || len([]rune(detail)) > 45 {
			detail = fmt.Sprintf("%d 集", len(groups[label]))
		}
		out = append(out, fmt.Sprintf("   • %s（%s）", label, detail))
	}
	return out
}

// buildCard 按 Symedia「Emby 通知」的样式排版
// buildCard 单集卡片
func buildCardOne(p payload, e epEntry, epName string, now time.Time) string {
	kind := mediaTypeName(p.Item.Type)
	series := seriesName(p)
	head := fmt.Sprintf("🔄 %s %s", kind, series)
	if e.ep > 0 {
		head += fmt.Sprintf(" S%02dE%02d", e.season, e.ep)
	}
	if epName != "" {
		head += " " + epName
	}
	head += " 洗版成功"

	lines := []string{head}
	if e.oldQ != "" {
		lines = append(lines, "📊 旧画质："+e.oldQ)
	}
	if e.newQ != "" {
		lines = append(lines, "📊 新画质："+e.newQ)
	}
	if e.oldQ == "" && e.newQ == "" {
		if q := qualityOf(p.Description); q != "" {
			lines = append(lines, "📊 画质："+q)
		}
	}
	return finishCard(p, lines, now)
}

// buildCardSummary 批量汇总卡片
func buildCardSummary(p payload, entries []epEntry, now time.Time) string {
	kind := mediaTypeName(p.Item.Type)
	series := seriesName(p)
	lines := []string{fmt.Sprintf("🔄 %s %s 洗版成功（%d 集）", kind, series, len(entries))}
	if r := epRanges(entries); r != "" {
		lines = append(lines, "📺 集数："+r)
	}
	if q := qualitySummary(entries); len(q) > 0 {
		lines = append(lines, q...)
	}
	return finishCard(p, lines, now)
}

func seriesName(p payload) string {
	series := strings.TrimSpace(p.Item.Name)
	if i := strings.Index(p.Title, "·"); i > 0 {
		series = strings.TrimSpace(p.Title[:i])
	}
	return series
}

// finishCard 追加评分/类型/影号/时间并做长度保护
func finishCard(p payload, lines []string, now time.Time) string {
	kind := mediaTypeName(p.Item.Type)
	if p.Item.CommunityRating > 0 {
		lines = append(lines, fmt.Sprintf("⭐ 评分：%.1f/10", p.Item.CommunityRating))
	}
	lines = append(lines, "📚 类型："+kind)
	if t := p.Item.ProviderIDs["Tmdb"]; t != "" {
		lines = append(lines, "🎬 TMDB ID："+t)
	}
	if t := p.Item.ProviderIDs["Imdb"]; t != "" {
		lines = append(lines, "🎞️  IMDB ID："+t)
	}
	lines = append(lines, "🕒 通知时间："+now.Format("2006-01-02 15:04:05"))
	return clampCaption(strings.Join(lines, "\n"), 1000)
}

// clampCaption 保证不超过 Telegram 的 1024 字符限制（图片说明）
func clampCaption(s string, max int) string {
	if len([]rune(s)) <= max {
		return s
	}
	runes := []rune(s)
	head := string(runes[:max-20])
	if i := strings.LastIndex(head, "\n"); i > 0 {
		head = head[:i]
	}
	return head + "\n…（内容过长已截断）"
}

// episodeIndex 一次查询该剧所有单集标题，返回 map[season<<8|ep]名称
func (n *notifier) episodeIndex(ctx context.Context, seriesID string) map[[2]int]string {
	out := map[[2]int]string{}
	if n.cfg.NovaURL == "" || n.cfg.NovaKey == "" || seriesID == "" {
		return out
	}
	u := fmt.Sprintf("%s/Items?ParentId=%s&Recursive=true&IncludeItemTypes=Episode&Fields=Name,IndexNumber,ParentIndexNumber&api_key=%s",
		n.cfg.NovaURL, seriesID, n.cfg.NovaKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return out
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out
	}
	var data struct {
		Items []struct {
			Name              string `json:"Name"`
			IndexNumber       int    `json:"IndexNumber"`
			ParentIndexNumber int    `json:"ParentIndexNumber"`
		} `json:"Items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&data); err != nil {
		return out
	}
	for _, it := range data.Items {
		out[[2]int{it.ParentIndexNumber, it.IndexNumber}] = strings.TrimSpace(it.Name)
	}
	return out
}

// episodeName 查单集标题
func (n *notifier) episodeName(ctx context.Context, seriesID string, season, episode int) string {
	if seriesID == "" || episode <= 0 || n.cfg.NovaURL == "" || n.cfg.NovaKey == "" {
		return ""
	}
	return n.episodeIndex(ctx, seriesID)[[2]int{season, episode}]
}

// ---------------- 发送 ----------------

type notifier struct {
	cfg    config
	client *http.Client
}

func newHTTPClient(proxyURL string, timeout time.Duration) *http.Client {
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        16,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	if proxyURL != "" {
		if u, err := url.Parse(proxyURL); err == nil {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

// fetchPoster 优先取横版剧照（Backdrop，16:9），没有就退回竖版海报（Primary）。
func (n *notifier) fetchPoster(ctx context.Context, itemID string) []byte {
	if b := n.fetchImage(ctx, itemID, "Backdrop", 1000); b != nil {
		return b
	}
	return n.fetchImage(ctx, itemID, "Primary", 800)
}

func (n *notifier) fetchImage(ctx context.Context, itemID, kind string, maxWidth int) []byte {
	if n.cfg.NovaURL == "" || n.cfg.NovaKey == "" || itemID == "" {
		return nil
	}
	u := fmt.Sprintf("%s/Items/%s/Images/%s?maxWidth=%d&quality=90&api_key=%s",
		n.cfg.NovaURL, itemID, kind, maxWidth, n.cfg.NovaKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	resp, err := n.client.Do(req)
	if err != nil {
		log.Printf("[warn] 取%s失败: %v", kind, err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/") {
		return nil
	}
	blob, err := io.ReadAll(io.LimitReader(resp.Body, 6<<20))
	if err != nil || len(blob) < 1024 {
		return nil
	}
	return blob
}

// photoRetryWaits 是 sendPhoto 在网络错误时的短重试等待间隔（共尝试 len+1 次）。
var photoRetryWaits = []time.Duration{2 * time.Second, 4 * time.Second}

func (n *notifier) send(ctx context.Context, caption, itemID string) error {
	if n.cfg.DryRun {
		log.Printf("[dry-run] 将发送:\n%s", caption)
		return nil
	}

	photo := n.fetchPoster(ctx, itemID)
	if len(photo) > 0 {
		// sendPhoto 遇到代理抖动/超时（EOF 等）先在本地短重试（最多 3 次，间隔 2s/4s），
		// 避免以前「一次失败就降级文字并返回 nil」导致外层 sendWithRetry 不重试、丢海报。
		for i := 0; i <= len(photoRetryWaits); i++ {
			if i > 0 {
				w := photoRetryWaits[i-1]
				select {
				case <-ctx.Done():
					return n.sendText(ctx, caption)
				case <-time.After(w):
				}
			}
			pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			err := n.sendPhoto(pctx, caption, photo)
			cancel()
			if err == nil {
				if i > 0 {
					log.Printf("[retry] sendPhoto 第 %d 次尝试成功", i+1)
				}
				return nil
			}
			if !retryable(err) {
				log.Printf("[warn] sendPhoto 永久失败（%v），直接降级为文字", err)
				break
			}
			log.Printf("[warn] sendPhoto 第 %d 次失败: %v", i+1, err)
		}
		log.Printf("[warn] sendPhoto 重试后仍失败，降级为文字")
	}
	return n.sendText(ctx, caption)
}

func (n *notifier) sendPhoto(ctx context.Context, caption string, photo []byte) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("chat_id", n.cfg.ChatID); err != nil {
		return err
	}
	if err := w.WriteField("caption", caption); err != nil {
		return err
	}
	fw, err := w.CreateFormFile("photo", "poster.jpg")
	if err != nil {
		return err
	}
	if _, err := fw.Write(photo); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}

	u := fmt.Sprintf("https://api.telegram.org/bot%s/sendPhoto", n.cfg.BotToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	return n.do(req)
}

func (n *notifier) sendText(ctx context.Context, caption string) error {
	form := url.Values{}
	form.Set("chat_id", n.cfg.ChatID)
	form.Set("text", caption)
	u := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", n.cfg.BotToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return n.do(req)
}

// 是否值得重试：网络错误、超时、5xx 都重试；400/401/403 这类永久错误不重试
func retryable(err error) bool {
	msg := err.Error()
	for _, code := range []string{"telegram 400", "telegram 401", "telegram 403"} {
		if strings.Contains(msg, code) {
			return false
		}
	}
	return true
}

// sendWithRetry 最多尝试 3 次，间隔 2s / 5s。
// 每次重试都重新走一遍 send（重新取图），因此两次尝试之间不持有图片内存。
func (n *notifier) sendWithRetry(ctx context.Context, caption, itemID string) error {
	waits := []time.Duration{0, 2 * time.Second, 5 * time.Second}
	var lastErr error
	for i, w := range waits {
		if w > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(w):
			}
		}
		attemptCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		lastErr = n.send(attemptCtx, caption, itemID)
		cancel()
		if lastErr == nil {
			if i > 0 {
				log.Printf("[retry] 第 %d 次尝试成功", i+1)
			}
			return nil
		}
		if !retryable(lastErr) {
			return lastErr
		}
		log.Printf("[warn] 第 %d 次发送失败: %v", i+1, lastErr)
	}
	return lastErr
}

func (n *notifier) do(req *http.Request) error {
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// ---------------- HTTP 服务 ----------------

type server struct {
	cfg   config
	dedup *deduper
	tg    *notifier
	logs  *logBuffer

	scan   *scanStore
	scanMu sync.Mutex

	// mediaClient 用于调用 NovaEmby 的按需媒体信息探测（ffprobe 可能较慢，超时比普通 API 长）。
	mediaClient *http.Client

	// cd2Queue 缓冲 CloudDrive2 文件变动事件，由 cd2Worker 异步处理。
	cd2Queue chan string

	// cd2Dedup 是 CD2 触发专用的短去重窗口（连续覆盖不应被 60 秒的 /hook 去重吞掉）。
	cd2Dedup *deduper
	// fillSem 限制后台“新条目基线补齐”任务的并发数。
	fillSem chan struct{}

	started time.Time
	cpu     *cpuSampler
}

func (s *server) handleHook(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		log.Printf("[deny] /hook 鉴权失败: %s", r.RemoteAddr)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "read body"})
		return
	}
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
		return
	}

	event := p.Event
	if event == "" {
		event = p.NovaEmby.Type
	}
	if isScanCompletedEvent(event) {
		s.handleScanCompleted(w, r, p)
		return
	}
	if !strings.Contains(event, "versionchanged") && !strings.Contains(event, "version_changed") {
		log.Printf("[skip] 非洗版事件: %s", event)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skipped": true})
		return
	}

	key := p.Item.ID + "|" + p.Description
	if s.dedup.Hit(key) {
		log.Printf("[skip] 重复事件: %s", key)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deduped": true})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	if s.cfg.SkipNoCompare {
		entries := parseDescription(p.Description)
		hasCmp := false
		for _, e := range entries {
			if e.oldQ != "" && e.newQ != "" {
				hasCmp = true
				break
			}
		}
		if !hasCmp {
			log.Printf("[skip] 无画质对照（SKIP_NO_COMPARE 已开启）: %s", clampCaption(p.Description, 200))
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skipped": true, "reason": "no_compare"})
			return
		}
	}

	now := time.Now()
	captions := s.buildCaptions(ctx, p, now)

	// 配置了延迟：立刻回 200，后台等待后再发，避免上游 Webhook 超时
	if s.cfg.Delay > 0 {
		itemID := p.Item.ID
		go func() {
			time.Sleep(s.cfg.Delay)
			bg, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			if err := s.sendAll(bg, captions, itemID); err != nil {
				log.Printf("[error] 延迟发送失败: %v", err)
				return
			}
			logSent("sent+"+s.cfg.Delay.String(), captions)
		}()
		log.Printf("[queued] 延迟 %s 后发送 %d 条: %s", s.cfg.Delay, len(captions), headLine(captions[0]))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "queued": true, "count": len(captions), "delay_seconds": int(s.cfg.Delay.Seconds()),
		})
		return
	}

	if err := s.sendAll(ctx, captions, p.Item.ID); err != nil {
		log.Printf("[error] 发送失败: %v", err)
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	logSent("sent", captions)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(captions)})
}

// logSent 把发送成功的 caption 写入日志（供 /logs 页面解析成洗版记录）。
// 单条：一行完整 caption；多条：第一条带「共 N 条」前缀，其余各一行。
func logSent(tag string, captions []string) {
	flat := func(c string) string { return strings.ReplaceAll(c, "\n", " / ") }
	if len(captions) == 1 {
		log.Printf("[%s] (版本替换) %s", tag, flat(captions[0]))
		return
	}
	log.Printf("[%s] (版本替换) 共 %d 条，首条: %s", tag, len(captions), flat(captions[0]))
	for _, c := range captions[1:] {
		log.Printf("[%s] (版本替换) %s", tag, flat(c))
	}
}

// buildCaptions 根据 BATCH_MODE 生成一条汇总或每集一条
func (s *server) buildCaptions(ctx context.Context, p payload, now time.Time) []string {
	entries := parseDescription(p.Description)

	if len(entries) == 0 {
		return []string{buildCardOne(p, epEntry{}, "", now)}
	}
	if len(entries) == 1 {
		e := entries[0]
		if e.oldQ == "" && e.newQ == "" {
			log.Printf("[warn] 描述里没有可解析的画质对照，原文: %s", clampCaption(p.Description, 300))
		}
		return []string{buildCardOne(p, e, s.tg.episodeName(ctx, p.Item.ID, e.season, e.ep), now)}
	}
	// 汇总 / 拆分 / 自动（默认：不超过 splitMax 集就每集一条）
	switch s.cfg.BatchMode {
	case "summary":
		return []string{buildCardSummary(p, entries, now)}
	case "split":
		// 继续走拆分
	default: // auto
		if len(entries) > s.cfg.SplitMax {
			return []string{buildCardSummary(p, entries, now)}
		}
	}

	names := s.tg.episodeIndex(ctx, p.Item.ID)
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, buildCardOne(p, e, names[[2]int{e.season, e.ep}], now))
	}
	return out
}

// sendAll 逐条发送；多条之间间隔 800ms，避免触发 Telegram 限流
func (s *server) sendAll(ctx context.Context, captions []string, itemID string) error {
	for i, c := range captions {
		if err := s.tg.sendWithRetry(ctx, c, itemID); err != nil {
			return err
		}
		if i < len(captions)-1 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(800 * time.Millisecond):
			}
		}
	}
	return nil
}

// authorized 校验 ?token= / X-Auth-Token / Authorization: Bearer。
// AUTH_TOKEN 为空时不启用鉴权。
func (s *server) authorized(r *http.Request) bool {
	if s.cfg.AuthToken == "" {
		return true
	}
	tok := r.URL.Query().Get("token")
	if tok == "" {
		tok = r.Header.Get("X-Auth-Token")
	}
	if tok == "" {
		if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
			tok = strings.TrimSpace(strings.TrimPrefix(a, "Bearer "))
		}
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(s.cfg.AuthToken)) == 1
}

func (s *server) handleLogs(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("401 unauthorized：请带上 ?token=xxx\n"))
		return
	}
	n := 200
	if v := r.URL.Query().Get("lines"); v != "" {
		if x, err := strconv.Atoi(v); err == nil && x > 0 && x <= logRingSize {
			n = x
		}
	}
	format := r.URL.Query().Get("format")
	if (format == "html" || format == "json") && r.URL.Query().Get("lines") == "" {
		n = logRingSize
	}
	lines := s.logs.Tail(n)

	switch format {
	case "html":
		s.renderLogsHTML(w, lines)
		return
	case "json":
		writeJSON(w, http.StatusOK, map[string]any{"lines": lines})
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(strings.Join(lines, "\n") + "\n"))
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	cores := float64(runtime.NumCPU())
	if s.cpu == nil {
		s.cpu = newCPUSampler()
	}
	s.cpu.start()
	pct, quotaCores, cpuOK := s.cpu.sampleCPU()
	if quotaCores > 0 {
		cores = quotaCores
	}
	resp := map[string]any{
		"ok":         true,
		"service":    "washook",
		"version":    version,
		"heap_mb":    float64(m.HeapAlloc) / 1024 / 1024,
		"sys_mb":     float64(m.Sys) / 1024 / 1024,
		"goroutines": runtime.NumGoroutine(),
		"uptime_sec": int64(time.Since(s.started).Seconds()),
		"cpu_cores":  cores,
	}
	if cpuOK {
		resp["cpu_percent"] = pct
	}
	if la := readLoadAvg(); la >= 0 {
		resp["load_avg"] = la
	}
	writeJSON(w, http.StatusOK, resp)
}

func headLine(s string) string {
	if i := strings.Index(s, "\n"); i > 0 {
		return s[:i]
	}
	return s
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	b, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(b)
}

func main() {
	cfg := loadConfig()
	if cfg.BotToken == "" || cfg.ChatID == "" {
		log.Fatal("缺少 BOT_TOKEN 或 CHAT_ID")
	}

	logs := newLogBuffer(logRingSize)
	writers := []io.Writer{os.Stdout, logs}
	var rot *rotateWriter
	if lp := strings.TrimSpace(os.Getenv("LOG_FILE")); lp != "" {
		maxBytes := int64(envInt("LOG_MAX_MB", 5)) << 20
		rw, err := newRotateWriter(lp, maxBytes)
		if err != nil {
			log.Printf("[warn] 无法写入日志文件 %s（将只写 stdout）: %v", lp, err)
		} else {
			rot = rw
			writers = append(writers, rw)
		}
	}
	log.SetOutput(io.MultiWriter(writers...))
	if rot != nil {
		defer rot.Close()
	}

	s := &server{
		cfg:         cfg,
		dedup:       newDeduper(cfg.Dedupe),
		tg:          &notifier{cfg: cfg, client: newHTTPClient(cfg.ProxyURL, 30*time.Second)},
		logs:        logs,
		scan:        newScanStore(cfg.StateFile),
		mediaClient: newHTTPClient(cfg.ProxyURL, 180*time.Second),
		cd2Queue:    make(chan string, 64),
		cd2Dedup:    newDeduper(10 * time.Second),
		fillSem:     make(chan struct{}, 3),
		cpu:         newCPUSampler(),
		started:     time.Now(),
	}
	s.cpu.start()

	mux := http.NewServeMux()
	mux.HandleFunc("/hook", s.handleHook)
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/logs", s.handleLogs)
	mux.HandleFunc("/cd2-webhook", s.handleCD2Webhook)
	mux.HandleFunc("/logo.png", s.handleLogo)
	mux.HandleFunc("/favicon.ico", s.handleLogo)

	for i := 0; i < 2; i++ {
		go s.cd2Worker()
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Listen,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Washook 启动 (%s): :%s  proxy=%s  nova=%s  dry_run=%v  dedupe=%s  auth=%s", version,
			cfg.Listen, orDash(cfg.ProxyURL), orDash(cfg.NovaURL), cfg.DryRun, cfg.Dedupe,
			map[bool]string{true: "on", false: "off"}[cfg.AuthToken != ""])
		if cfg.Delay > 0 {
			log.Printf("发货延迟: %s", cfg.Delay)
		}
		if lp := strings.TrimSpace(os.Getenv("LOG_FILE")); lp != "" {
			log.Printf("日志文件: %s（单文件上限 %d MB，保留 2 份）", lp, envInt("LOG_MAX_MB", 5))
		}
		log.Printf("扫描完成监听（同名覆盖检测）: 开  状态文件: %s  按需探测: %v", orDash(cfg.StateFile), cfg.ScanSyncMediaInfo)
		log.Printf("CD2 webhook 触发: /cd2-webhook  CD2_ROOT=%s（用 AUTH_TOKEN 鉴权）", orDash(cfg.CD2Root))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("监听失败: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	log.Println("已退出")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
