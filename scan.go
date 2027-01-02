package main

// 「扫描完成」同名覆盖检测
//
// NovaEmby 的 library.version_changed 只在媒体源（文件名/路径）变化时触发。
// 同名覆盖（路径不变、文件内容变了）只会让扫描把条目算成 updated，不会发洗版事件。
// 这里订阅 library.scan_completed：扫描有增/改/删后，逐页拉该库条目的 MediaSources
// 指纹跟上次的记录比对；指纹变了、路径没变 → 视为同名覆盖，补发一张洗版卡。

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------------- 扫描事件计数 ----------------

type scanCounts struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
}

var scanCountRe = regexp.MustCompile(`(新增|更新|删除)\s*(\d+)`)

// parseScanCounts 从扫描完成的 Description 里解析计数，如 "更新 1\n用时 不到 1 秒"。
func parseScanCounts(desc string) scanCounts {
	var c scanCounts
	for _, m := range scanCountRe.FindAllStringSubmatch(desc, -1) {
		n, _ := strconv.Atoi(m[2])
		switch m[1] {
		case "新增":
			c.Added = n
		case "更新":
			c.Updated = n
		case "删除":
			c.Removed = n
		}
	}
	return c
}

func isScanCompletedEvent(event string) bool {
	e := strings.ToLower(event)
	return strings.Contains(e, "scancompleted") || strings.Contains(e, "scan_completed")
}

// ---------------- NovaEmby 条目结构（只取用到的字段） ----------------

type mediaStream struct {
	Type             string  `json:"Type"`
	Codec            string  `json:"Codec"`
	Width            int     `json:"Width"`
	Height           int     `json:"Height"`
	VideoRange       string  `json:"VideoRange"`
	BitDepth         int     `json:"BitDepth"`
	AverageFrameRate float64 `json:"AverageFrameRate"`
	BitRate          int64   `json:"BitRate"`
	Channels         int     `json:"Channels"`
	Language         string  `json:"Language"`
}

type mediaSource struct {
	Size         int64         `json:"Size"`
	Bitrate      int64         `json:"Bitrate"`
	RunTimeTicks int64         `json:"RunTimeTicks"`
	Container    string        `json:"Container"`
	Path         string        `json:"Path"`
	MediaStreams []mediaStream `json:"MediaStreams"`
}

type scanItem struct {
	ID                string            `json:"Id"`
	Name              string            `json:"Name"`
	Type              string            `json:"Type"`
	SeriesID          string            `json:"SeriesId"`
	SeriesName        string            `json:"SeriesName"`
	ParentIndexNumber int               `json:"ParentIndexNumber"`
	IndexNumber       int               `json:"IndexNumber"`
	CommunityRating   float64           `json:"CommunityRating"`
	ProviderIDs       map[string]string `json:"ProviderIds"`
	MediaSources      []mediaSource     `json:"MediaSources"`
}

// ---------------- 指纹 / 画质 ----------------

// mediaFingerprint 把媒体源（大小/码率/时长/容器 + 每条流的编码/分辨率/动态范围/帧率等）压成 128 位摘要。
func mediaFingerprint(srcs []mediaSource) [16]byte {
	h := sha1.New()
	for i, m := range srcs {
		fmt.Fprintf(h, "S%d|%d|%d|%d|%s|", i, m.Size, m.Bitrate, m.RunTimeTicks, m.Container)
		for _, st := range m.MediaStreams {
			fmt.Fprintf(h, "%s|%s|%d|%d|%s|%d|%.2f|%d|%d|%s|",
				st.Type, st.Codec, st.Width, st.Height, st.VideoRange, st.BitDepth,
				st.AverageFrameRate, st.BitRate, st.Channels, st.Language)
		}
		fmt.Fprint(h, "\n")
	}
	var out [16]byte
	copy(out[:], h.Sum(nil)[:16])
	return out
}

// pathHashOf 把所有媒体源的路径排序后求 128 位摘要，用来判断「路径/文件名有没有变」。
func pathHashOf(srcs []mediaSource) [16]byte {
	paths := make([]string, 0, len(srcs))
	for _, m := range srcs {
		paths = append(paths, m.Path)
	}
	sort.Strings(paths)
	sum := sha1.Sum([]byte(strings.Join(paths, "\n")))
	var out [16]byte
	copy(out[:], sum[:16])
	return out
}

func sourceSize(srcs []mediaSource) int64 {
	if len(srcs) == 0 {
		return 0
	}
	return srcs[0].Size
}

func sourceBitrate(srcs []mediaSource) int64 {
	if len(srcs) == 0 {
		return 0
	}
	return srcs[0].Bitrate
}

// qualityFromSources 从 MediaStreams 生成画质文字（跟文件名解析的 qualityOf 风格一致）。
func qualityFromSources(srcs []mediaSource) string {
	for _, m := range srcs {
		for _, st := range m.MediaStreams {
			if strings.EqualFold(st.Type, "Video") {
				return qualityFromVideoStream(st)
			}
		}
	}
	return ""
}

func qualityFromVideoStream(st mediaStream) string {
	parts := []string{}
	switch {
	case st.Width >= 3000 || st.Height >= 1500:
		parts = append(parts, "2160p")
	case st.Width >= 1800 || st.Height >= 900:
		parts = append(parts, "1080p")
	case st.Width >= 1200 || st.Height >= 600:
		parts = append(parts, "720p")
	}
	if st.AverageFrameRate >= 45 {
		parts = append(parts, fmt.Sprintf("%.0ffps", st.AverageFrameRate))
	}
	vr := strings.ToUpper(strings.ReplaceAll(st.VideoRange, " ", ""))
	switch {
	case strings.Contains(vr, "DOVI") || strings.Contains(vr, "DOLBYVISION"):
		parts = append(parts, "DV")
	case strings.Contains(vr, "HDR10+"):
		parts = append(parts, "HDR10+")
	case strings.Contains(vr, "HDR10"):
		parts = append(parts, "HDR10")
	case strings.Contains(vr, "HDR"):
		parts = append(parts, "HDR")
	case strings.Contains(vr, "SDR"):
		parts = append(parts, "SDR")
	}
	switch strings.ToLower(st.Codec) {
	case "hevc", "h265":
		parts = append(parts, "H265")
	case "h264", "avc":
		parts = append(parts, "H264")
	case "":
	default:
		parts = append(parts, strings.ToUpper(st.Codec))
	}
	return strings.Join(parts, " ")
}

func humanSize(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.2f %s", f, units[i])
}

func humanBitrate(n int64) string {
	return fmt.Sprintf("%.1f Mbps", float64(n)/1e6)
}

// ---------------- 同名覆盖判定 ----------------

// scanVerdict 是一次扫描对比后对该条目应采取的动作。
type scanVerdict int

const (
	// scanNoChange：无变化，或只是媒体信息被补全/修正（不应通知洗版）。
	scanNoChange scanVerdict = iota
	// scanPathChanged：路径/文件名变了，交给 NovaEmby 的 version_changed 事件。
	scanPathChanged
	// scanDefer：同一路径下文件大小变了，但新文件的媒体信息还没探测完；
	// 先保留旧基线，等下一轮扫描补齐后再比较。
	scanDefer
	// scanOverwrite：确认是同名覆盖，发洗版卡。
	scanOverwrite
)

// classifyScanChange 判断旧基线到当前快照的变化是否构成「同名覆盖」。
//
// NovaEmby 入库后，媒体信息（MediaStreams）可能过一段时间才探测出来。这会让指纹
// 发生变化，但文件并没有被替换——如果只看指纹，就会把「补全媒体信息」误报成洗版
// （而且旧画质为空）。所以这里要求：
//   - 旧基线必须有完整媒体信息（有视频流画质 + 文件大小）；
//   - 新快照的媒体信息也要完整；没探测完就保留旧基线，下一轮再看；
//   - 两次信息都完整时，只有文件大小真的变了才认为是同名覆盖。
func classifyScanChange(old, cur scanEntry) scanVerdict {
	if old.FP == cur.FP {
		return scanNoChange
	}
	if old.PH != cur.PH {
		return scanPathChanged
	}
	// 旧基线还没拿到媒体信息 → 这次可能只是补全，无法判断覆盖，静默更新基线。
	if old.Q == "" || old.Size <= 0 {
		return scanNoChange
	}
	// 新文件媒体信息还没探测完：保留旧基线，等下一轮扫描。
	if cur.Q == "" || cur.Size <= 0 {
		return scanDefer
	}
	// 同一路径、信息都完整但大小没变 → 指纹变化只是流信息修正，不是换文件。
	if old.Size == cur.Size {
		return scanNoChange
	}
	return scanOverwrite
}

// ---------------- 状态（紧凑结构 + gob 持久化） ----------------

type scanEntry struct {
	Lib     uint32   `json:"lib,omitempty"`
	FP      [16]byte `json:"fp"`
	PH      [16]byte `json:"ph"`
	Q       string   `json:"q,omitempty"`
	Size    int64    `json:"size,omitempty"`
	Bitrate int64    `json:"bitrate,omitempty"`
}

type scanStore struct {
	path    string
	entries map[string]scanEntry
}

func defaultStateFile() string {
	if p := strings.TrimSpace(os.Getenv("STATE_FILE")); p != "" {
		return p
	}
	if lp := strings.TrimSpace(os.Getenv("LOG_FILE")); lp != "" {
		return filepath.Join(filepath.Dir(lp), "novawash-hook-state.gob")
	}
	return ""
}

func newScanStore(path string) *scanStore {
	st := &scanStore{path: path, entries: map[string]scanEntry{}}
	if path == "" {
		return st
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return st
	}
	var e map[string]scanEntry
	if err := gob.NewDecoder(bytes.NewReader(b)).Decode(&e); err == nil && e != nil {
		st.entries = e
	}
	return st
}

func (st *scanStore) save() {
	if st.path == "" {
		return
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(st.entries); err != nil {
		log.Printf("[warn] 编码扫描状态失败: %v", err)
		return
	}
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		log.Printf("[warn] 写入扫描状态失败: %v", err)
		return
	}
	if err := os.Rename(tmp, st.path); err != nil {
		log.Printf("[warn] 重命名扫描状态失败: %v", err)
	}
}

// ---------------- 拉取媒体库条目（逐页回调，不在内存里攒整个库） ----------------

func (n *notifier) walkLibraryItems(ctx context.Context, libID string, fn func(scanItem)) error {
	if n.cfg.NovaURL == "" || n.cfg.NovaKey == "" {
		return fmt.Errorf("未配置 NOVA_URL / NOVA_KEY")
	}
	const page = 500
	total := 0
	for start := 0; ; start += page {
		q := url.Values{}
		q.Set("ParentId", libID)
		q.Set("Recursive", "true")
		q.Set("IncludeItemTypes", "Episode,Movie")
		q.Set("Fields", "MediaSources,ProviderIds,Path")
		q.Set("EnableImages", "false")
		q.Set("EnableUserData", "false")
		q.Set("Limit", strconv.Itoa(page))
		q.Set("StartIndex", strconv.Itoa(start))
		q.Set("api_key", n.cfg.NovaKey)
		u := n.cfg.NovaURL + "/Items?" + q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		resp, err := n.client.Do(req)
		if err != nil {
			return err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		var data struct {
			Items            []scanItem `json:"Items"`
			TotalRecordCount int        `json:"TotalRecordCount"`
		}
		decErr := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&data)
		resp.Body.Close()
		if decErr != nil {
			return decErr
		}
		for _, it := range data.Items {
			fn(it)
		}
		total += len(data.Items)
		if len(data.Items) < page || (data.TotalRecordCount > 0 && total >= data.TotalRecordCount) {
			break
		}
	}
	return nil
}

// seriesMeta 取剧集的评分 / 外部 ID（用于卡片上的 ⭐ 和 TMDB/IMDB）。
func (n *notifier) seriesMeta(ctx context.Context, seriesID string) (float64, map[string]string, bool) {
	if seriesID == "" || n.cfg.NovaURL == "" || n.cfg.NovaKey == "" {
		return 0, nil, false
	}
	u := fmt.Sprintf("%s/Items?Ids=%s&Fields=CommunityRating,ProviderIds&api_key=%s",
		n.cfg.NovaURL, url.QueryEscape(seriesID), n.cfg.NovaKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, nil, false
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return 0, nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, nil, false
	}
	var data struct {
		Items []struct {
			CommunityRating float64           `json:"CommunityRating"`
			ProviderIDs     map[string]string `json:"ProviderIds"`
		} `json:"Items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&data); err != nil || len(data.Items) == 0 {
		return 0, nil, false
	}
	return data.Items[0].CommunityRating, data.Items[0].ProviderIDs, true
}

// ---------------- 处理扫描完成 ----------------

func (s *server) handleScanCompleted(w http.ResponseWriter, r *http.Request, p payload) {
	libID := p.Item.ID
	counts := parseScanCounts(p.Description)
	log.Printf("[scan] 扫描完成: %s (库 %s) 新增 %d 更新 %d 删除 %d",
		p.Item.Name, libID, counts.Added, counts.Updated, counts.Removed)

	if libID == "" || counts.Added+counts.Updated+counts.Removed == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skipped": true})
		return
	}
	if s.cfg.NovaURL == "" || s.cfg.NovaKey == "" {
		log.Printf("[scan] 未配置 NOVA_URL / NOVA_KEY，无法比对媒体信息")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skipped": true, "reason": "no_nova"})
		return
	}

	go s.processScan(libID, p.Item.Name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "queued": true})
}

// processScan 逐页拉该库条目，跟上次的指纹比对，发现「同名覆盖」就发洗版卡。
func (s *server) processScan(libID, libName string) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	libNum, _ := strconv.ParseUint(libID, 10, 32)

	newEntries := make(map[string]scanEntry, 512)
	type candidate struct {
		it  scanItem
		old scanEntry
		cur scanEntry
	}
	var changed []candidate
	baseline := 0
	total := 0
	deferred := 0

	err := s.tg.walkLibraryItems(ctx, libID, func(it scanItem) {
		total++
		cur := scanEntry{
			Lib:     uint32(libNum),
			FP:      mediaFingerprint(it.MediaSources),
			PH:      pathHashOf(it.MediaSources),
			Q:       internQuality(qualityFromSources(it.MediaSources)),
			Size:    sourceSize(it.MediaSources),
			Bitrate: sourceBitrate(it.MediaSources),
		}
		old, ok := s.scan.entries[it.ID]
		if !ok {
			baseline++
			newEntries[it.ID] = cur
			return
		}
		switch classifyScanChange(old, cur) {
		case scanOverwrite:
			changed = append(changed, candidate{it: it, old: old, cur: cur})
			newEntries[it.ID] = cur
		case scanDefer:
			// 新媒体信息还没探测完：先把旧基线留在状态里，下一轮扫描继续比较。
			deferred++
			newEntries[it.ID] = old
		default:
			// 无变化 / 路径变了（交给 version_changed）/ 只是补全媒体信息 → 更新基线。
			newEntries[it.ID] = cur
		}
	})
	if err != nil {
		log.Printf("[scan] 拉取媒体库 %s(%s) 条目失败: %v", libName, libID, err)
		return
	}

	removed := 0
	for id, e := range s.scan.entries {
		if e.Lib == uint32(libNum) {
			if _, ok := newEntries[id]; !ok {
				delete(s.scan.entries, id)
				removed++
			}
		}
	}
	for id, e := range newEntries {
		s.scan.entries[id] = e
	}
	s.scan.save()

	if len(changed) == 0 {
		log.Printf("[scan] %s(%s): %d 条，无同名覆盖（新基线 %d，移除 %d，待补全 %d）",
			libName, libID, total, baseline, removed, deferred)
		return
	}
	log.Printf("[scan] %s(%s): 发现 %d 条同名覆盖（共 %d 条，新基线 %d，移除 %d，待补全 %d）",
		libName, libID, len(changed), total, baseline, removed, deferred)

	now := time.Now()
	for _, c := range changed {
		s.sendScanCard(ctx, c.it, c.old, c.cur, now)
	}
}

// 画质文字字符串会大量重复，做一次 intern 省内存。
var qualityIntern = map[string]string{}

func internQuality(q string) string {
	if v, ok := qualityIntern[q]; ok {
		return v
	}
	qualityIntern[q] = q
	return q
}

func (s *server) sendScanCard(ctx context.Context, it scanItem, old, cur scanEntry, now time.Time) {
	p, epName, posterID := s.scanCardPayload(ctx, it)
	e := epEntry{season: it.ParentIndexNumber, ep: it.IndexNumber, oldQ: old.Q, newQ: cur.Q}
	caption := buildScanCard(p, e, epName, old, cur, now)
	if err := s.tg.sendWithRetry(ctx, caption, posterID); err != nil {
		log.Printf("[error] 同名覆盖通知发送失败: %v", err)
		return
	}
	log.Printf("[sent] (同名覆盖) %s", strings.ReplaceAll(caption, "\n", " / "))
}

// scanCardPayload 用条目信息拼出 buildCard 需要的 payload（剧集要补剧集本身的评分/外部 ID）。
func (s *server) scanCardPayload(ctx context.Context, it scanItem) (payload, string, string) {
	var p payload
	epName := ""
	posterID := it.ID

	if strings.EqualFold(it.Type, "Episode") {
		name := strings.TrimSpace(it.SeriesName)
		if name == "" {
			name = it.Name
		}
		p.Item.Type = "Series"
		p.Item.Name = name
		p.Item.ID = it.SeriesID
		posterID = it.SeriesID
		epName = it.Name
		if r, ids, ok := s.tg.seriesMeta(ctx, it.SeriesID); ok {
			p.Item.CommunityRating = r
			p.Item.ProviderIDs = ids
		}
	} else {
		p.Item.Type = it.Type
		p.Item.Name = it.Name
		p.Item.ID = it.ID
		p.Item.CommunityRating = it.CommunityRating
		p.Item.ProviderIDs = it.ProviderIDs
	}
	if p.Item.Name == "" {
		p.Item.Name = it.Name
	}
	p.Title = p.Item.Name + " · 媒体洗版"
	return p, epName, posterID
}

// buildScanCard 跟 buildCardOne 一样的版式，多两行「大小/码率」的对比（有变化才显示）。
func buildScanCard(p payload, e epEntry, epName string, old, cur scanEntry, now time.Time) string {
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
	if old.Size > 0 && cur.Size > 0 && old.Size != cur.Size {
		lines = append(lines, fmt.Sprintf("📦 大小：%s → %s", humanSize(old.Size), humanSize(cur.Size)))
	}
	if old.Bitrate > 0 && cur.Bitrate > 0 && old.Bitrate != cur.Bitrate {
		lines = append(lines, fmt.Sprintf("⚡ 码率：%s → %s", humanBitrate(old.Bitrate), humanBitrate(cur.Bitrate)))
	}
	return finishCard(p, lines, now)
}
