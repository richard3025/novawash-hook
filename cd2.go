package main

// CloudDrive2 文件变动 → 同名覆盖即时探测
//
// Symedia 在「同名覆盖」时不会通知 NovaEmby 刷新，.strm 路径没变也不会重新生成，
// 所以 NovaEmby 只能等下一次定时扫描。这里接收 CloudDrive2 的 file_system_watcher
// webhook：用文件路径反查 novawash 状态里的条目，然后让 NovaEmby 对单条强制重新
// 探测媒体信息，探测完成后按 v1.3.3 的完整性规则比对并在确认覆盖时立即发通知。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

type cd2WebhookPayload struct {
	Data []cd2WebhookChange `json:"data"`
}

type cd2WebhookChange struct {
	Action          string `json:"action"`
	IsDir           string `json:"is_dir"`
	SourceFile      string `json:"source_file"`
	DestinationFile string `json:"destination_file"`
}

// handleCD2Webhook 接收 CD2 的 file_system_watcher 事件。
// 只做解析、媒体文件过滤和入队，真正的探测在后台 worker 里执行，避免阻塞 CD2。
func (s *server) handleCD2Webhook(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "read body"})
		return
	}
	var p cd2WebhookPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
		return
	}

	queued, ignored := 0, 0
	for _, ch := range p.Data {
		pth, ok := cd2ChangedPath(ch)
		if !ok || !isMediaFilePath(pth) {
			ignored++
			continue
		}
		log.Printf("[cd2] 收到文件变动: action=%s path=%s", ch.Action, pth)
		select {
		case s.cd2Queue <- pth:
			queued++
		default:
			ignored++
			log.Printf("[warn] [cd2] 处理队列已满，忽略: %s", pth)
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "queued": queued, "ignored": ignored})
}

// cd2ChangedPath 取出一条变动里需要处理的文件路径。
// 删除事件忽略（覆盖流程里会先删旧文件再放入新文件，后面会有 create/rename）；
// rename/move 取目标文件；目录变动忽略。
func cd2ChangedPath(ch cd2WebhookChange) (string, bool) {
	if strings.EqualFold(strings.TrimSpace(ch.IsDir), "true") {
		return "", false
	}
	act := strings.ToLower(strings.TrimSpace(ch.Action))
	var p string
	switch act {
	case "create", "modify":
		p = strings.TrimSpace(ch.SourceFile)
		if p == "" {
			p = strings.TrimSpace(ch.DestinationFile)
		}
	case "rename", "move":
		p = strings.TrimSpace(ch.DestinationFile)
		if p == "" {
			p = strings.TrimSpace(ch.SourceFile)
		}
	default:
		return "", false
	}
	if p == "" {
		return "", false
	}
	return p, true
}

func isMediaFilePath(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".mkv", ".mp4", ".avi", ".mov", ".m4v", ".ts", ".m2ts", ".wmv", ".flv",
		".webm", ".mpg", ".mpeg", ".iso", ".rmvb", ".3gp", ".vob", ".strm":
		return true
	}
	return false
}

// cd2Worker 消费 CD2 变动队列。每个 worker 一次处理一条，处理期间会等待强制探测完成。
func (s *server) cd2Worker() {
	for pth := range s.cd2Queue {
		s.handleCD2Path(pth)
	}
}

// handleCD2Path 把 CD2 文件路径映射到已跟踪的 NovaEmby 条目并触发强制探测。
func (s *server) handleCD2Path(rawPath string) {
	s.scanMu.Lock()
	itemID, old, ok := findTrackedItemByCD2Path(s.scan.entries, rawPath, s.cfg.CD2Root)
	s.scanMu.Unlock()
	if !ok {
		return
	}
	dedup := s.cd2Dedup
	if dedup == nil {
		dedup = s.dedup
	}
	if dedup != nil && dedup.Hit("cd2:"+itemID) {
		return
	}
	log.Printf("[cd2] 路径命中条目 %s（当前基线 Q=%q Size=%d），开始强制刷新媒体信息", itemID, old.Q, old.Size)
	s.processCD2Item(itemID)
}

// findTrackedItemByCD2Path 用路径哈希在状态里找条目。
// CD2 事件里的 source_file 可能带 /CloudNAS/CloudDrive 前缀，也可能只有 /115/...；
// 两种形式都会尝试。多版本条目的 PH 是多个路径合并后的哈希，单路径事件匹配不到
// （单版本条目占绝大多数，先按单路径处理）。
func findTrackedItemByCD2Path(entries map[string]scanEntry, rawPath, cd2Root string) (string, scanEntry, bool) {
	for _, p := range cd2PathVariants(rawPath, cd2Root) {
		h := pathHashOf([]mediaSource{{Path: p}})
		for id, e := range entries {
			if e.PH == h {
				return id, e, true
			}
		}
	}
	return "", scanEntry{}, false
}

func cd2PathVariants(rawPath, cd2Root string) []string {
	p := path.Clean("/" + strings.TrimPrefix(strings.TrimSpace(rawPath), "/"))
	out := []string{p}
	root := strings.TrimRight(strings.TrimSpace(cd2Root), "/")
	if root != "" && root != "/" {
		if p == root {
			// 根目录本身不会是一个媒体文件，保留即可。
		} else if strings.HasPrefix(p, root+"/") {
			out = append(out, strings.TrimPrefix(p, root))
		} else {
			out = append(out, path.Join(root, p))
		}
	}
	return out
}

// processCD2Item 对单条强制重新探测媒体信息，并和当前状态比对。
func (s *server) processCD2Item(itemID string) {
	s.scanMu.Lock()
	base, ok := s.scan.entries[itemID]
	s.scanMu.Unlock()
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	started := time.Now()
	old := base

	// 状态基线不完整时，先看 NovaEmby 刷新前的实时信息能不能当旧基线。
	if old.Q == "" || old.Size <= 0 {
		if it0, err := s.tg.fetchItem(ctx, itemID); err == nil {
			live := makeScanEntry(old.Lib, it0)
			if live.Q != "" && live.Size > 0 {
				s.scanMu.Lock()
				curBase, exists := s.scan.entries[itemID]
				if exists && (curBase.Q == "" || curBase.Size <= 0) {
					s.scan.entries[itemID] = live
					s.scan.save()
					old = live
				} else if exists {
					old = curBase
				}
				s.scanMu.Unlock()
				if old.Q != "" && old.Size > 0 {
					log.Printf("[cd2] 条目 %s 状态基线不完整，使用 NovaEmby 刷新前的实时信息作为旧基线: Q=%q Size=%d",
						itemID, old.Q, old.Size)
				}
			}
		}
	}

	if err := s.forceMediaInfoRefresh(ctx, itemID); err != nil {
		log.Printf("[warn] [cd2] 条目 %s 强制刷新失败: %v", itemID, err)
		return
	}
	log.Printf("[cd2] 条目 %s 已提交强制刷新（mediaInfo=full），等待媒体信息更新", itemID)

	if old.Q == "" || old.Size <= 0 {
		it, ok := s.waitForCompleteItem(ctx, itemID)
		if !ok {
			log.Printf("[warn] [cd2] 条目 %s 旧基线不完整，刷新后仍未拿到完整媒体信息（等待 %s）",
				itemID, time.Since(started).Round(time.Second))
			return
		}
		cur := makeScanEntry(base.Lib, it)
		if s.updateBaselineIfIncomplete(itemID, cur) {
			log.Printf("[cd2] 条目 %s 旧基线不完整，已建立基线（不通知）: Q=%q Size=%d",
				itemID, cur.Q, cur.Size)
		}
		return
	}

	it, ok := s.waitForCD2MediaChange(ctx, itemID, old)
	if !ok {
		log.Printf("[warn] [cd2] 条目 %s 强制刷新后未检测到媒体信息变化（等待 %s）",
			itemID, time.Since(started).Round(time.Second))
		return
	}

	cur := makeScanEntry(old.Lib, it)
	s.scanMu.Lock()
	base2, exists := s.scan.entries[itemID]
	if !exists {
		s.scanMu.Unlock()
		return
	}
	verdict := classifyScanChange(base2, cur)
	if verdict == scanDefer {
		s.scanMu.Unlock()
		log.Printf("[warn] [cd2] 条目 %s 刷新后媒体信息仍不完整，保留旧基线", itemID)
		return
	}
	s.scan.entries[itemID] = cur
	s.scan.save()
	s.scanMu.Unlock()

	if verdict == scanOverwrite {
		log.Printf("[cd2] 条目 %s 确认同名覆盖（耗时 %s），发送通知",
			itemID, time.Since(started).Round(time.Second))
		s.sendScanCard(ctx, it, base2, cur, time.Now())
	} else {
		log.Printf("[cd2] 条目 %s 刷新后判定无需通知（verdict=%d），更新基线", itemID, verdict)
	}
}

// forceMediaInfoRefresh 让 NovaEmby 对单条强制重新探测媒体信息。
// 用管理端接口指定 mediaInfo=full —— 只发 SyncMediaInfo 空请求会直接返回条目里
// 现存的旧媒体信息，不会重新跑 ffprobe。
func (s *server) forceMediaInfoRefresh(ctx context.Context, itemID string) error {
	if itemID == "" || s.cfg.NovaURL == "" || s.cfg.NovaKey == "" {
		return fmt.Errorf("条目 ID 或 NovaEmby 配置为空")
	}
	client := s.mediaClient
	if client == nil {
		client = s.tg.client
	}
	u := s.cfg.NovaURL + "/api/v1/admin/metadata/items/" + url.PathEscape(itemID) + "/refresh"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u,
		strings.NewReader(`{"metadata":"none","images":"none","mediaInfo":"full"}`))
	if err != nil {
		return err
	}
	req.Header.Set("X-Emby-Token", s.cfg.NovaKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("强制刷新 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

// waitForCD2MediaChange 轮询条目，直到强制探测写回新的媒体信息（指纹变化且画质/大小齐全）。
func (s *server) waitForCD2MediaChange(ctx context.Context, itemID string, old scanEntry) (scanItem, bool) {
	for {
		it, err := s.tg.fetchItem(ctx, itemID)
		if err == nil {
			cur := makeScanEntry(old.Lib, it)
			if cur.Q != "" && cur.Size > 0 && cur.FP != old.FP {
				return it, true
			}
		}
		select {
		case <-ctx.Done():
			return scanItem{}, false
		case <-time.After(2 * time.Second):
		}
	}
}
