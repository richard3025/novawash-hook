package main

// 新条目基线自动补齐
//
// NovaEmby 扫描完成（scan_completed）时，新条目的 MediaStreams 往往还没探测出来，
// 但实测正常入库约 18~24 秒后 MediaInfo 就会生成。这里在扫描后给新条目安排一次
// 延迟检查：如果到时已就绪就更新基线；还没就绪则强制刷新一次。这样下一次同名
// 覆盖到来时，基线已经完整，v1.3.5 的 CD2 触发才能真正生效。

import (
	"context"
	"log"
	"time"
)

// baselineCheckDelay 是扫描完成后等待 NovaEmby 自然探测的时间。
// 用变量是为了单测可以临时缩短。
var baselineCheckDelay = 25 * time.Second

const baselineFillMaxPerScan = 100

// scheduleBaselineFill 给一个新基线不完整的条目安排延迟补齐。
func (s *server) scheduleBaselineFill(itemID string) {
	time.AfterFunc(baselineCheckDelay, func() { s.fillBaseline(itemID) })
}

// fillBaseline 检查/强制探测单个新条目的媒体信息，并在仍不完整且状态仍为空时更新基线。
// 补齐基线不发通知（避免把首次入库/元数据完成误报成洗版）。
func (s *server) fillBaseline(itemID string) {
	s.scanMu.Lock()
	base, ok := s.scan.entries[itemID]
	s.scanMu.Unlock()
	if !ok || (base.Q != "" && base.Size > 0) {
		return
	}
	if s.fillSem != nil {
		s.fillSem <- struct{}{}
		defer func() { <-s.fillSem }()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Second)
	defer cancel()

	// 先看 NovaEmby 自己的探测是否已经完成
	if it, err := s.tg.fetchItem(ctx, itemID); err == nil {
		cur := makeScanEntry(base.Lib, it)
		if cur.Q != "" && cur.Size > 0 {
			if s.updateBaselineIfIncomplete(itemID, cur) {
				log.Printf("[baseline] 条目 %s 基线已补齐: Q=%q Size=%d", itemID, cur.Q, cur.Size)
			}
			return
		}
	}

	// 约 25 秒还没就绪：强制刷新一次，再等媒体信息写回
	if err := s.forceMediaInfoRefresh(ctx, itemID); err != nil {
		log.Printf("[warn] [baseline] 条目 %s 强制刷新失败: %v", itemID, err)
		return
	}
	it, ok := s.waitForCompleteItem(ctx, itemID)
	if !ok {
		log.Printf("[warn] [baseline] 条目 %s 等待媒体信息超时，暂不补齐", itemID)
		return
	}
	cur := makeScanEntry(base.Lib, it)
	if s.updateBaselineIfIncomplete(itemID, cur) {
		log.Printf("[baseline] 条目 %s 基线已补齐（强制刷新）: Q=%q Size=%d", itemID, cur.Q, cur.Size)
	}
}

// updateBaselineIfIncomplete 只在当前状态仍不完整时替换基线；如果已有更新（扫描/CD2 触发），
// 不覆盖它。返回是否实际写入。
func (s *server) updateBaselineIfIncomplete(itemID string, cur scanEntry) bool {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	base, ok := s.scan.entries[itemID]
	if !ok || (base.Q != "" && base.Size > 0) {
		return false
	}
	cur.Lib = base.Lib
	s.scan.entries[itemID] = cur
	s.scan.save()
	return true
}

// waitForCompleteItem 等待条目出现完整的 Q/Size（不要求与某个旧值不同）。
func (s *server) waitForCompleteItem(ctx context.Context, itemID string) (scanItem, bool) {
	for {
		it, err := s.tg.fetchItem(ctx, itemID)
		if err == nil && sourceSize(it.MediaSources) > 0 && qualityFromSources(it.MediaSources) != "" {
			return it, true
		}
		select {
		case <-ctx.Done():
			return scanItem{}, false
		case <-time.After(2 * time.Second):
		}
	}
}
