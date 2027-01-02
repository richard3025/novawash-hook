package main

import "testing"

func TestParseScanCounts(t *testing.T) {
	c := parseScanCounts("更新 1\n用时 不到 1 秒")
	if c.Updated != 1 || c.Added != 0 || c.Removed != 0 {
		t.Fatalf("unexpected counts: %+v", c)
	}
	c = parseScanCounts("新增 2 更新 3 删除 4")
	if c.Added != 2 || c.Updated != 3 || c.Removed != 4 {
		t.Fatalf("unexpected counts: %+v", c)
	}
	if c = parseScanCounts("没有数字"); c.Added+c.Updated+c.Removed != 0 {
		t.Fatalf("unexpected counts: %+v", c)
	}
}

func TestQualityFromVideoStream(t *testing.T) {
	st := mediaStream{Type: "Video", Codec: "hevc", Width: 3840, Height: 1608, VideoRange: "HDR 10", BitDepth: 10, AverageFrameRate: 25}
	if got := qualityFromVideoStream(st); got != "2160p HDR10 H265" {
		t.Fatalf("got %q", got)
	}
	st2 := mediaStream{Type: "Video", Codec: "h264", Width: 1920, Height: 1080, VideoRange: "SDR", AverageFrameRate: 60}
	if got := qualityFromVideoStream(st2); got != "1080p 60fps SDR H264" {
		t.Fatalf("got %q", got)
	}
}

func TestMediaFingerprintDetectsSizeChange(t *testing.T) {
	base := []mediaSource{{
		Size: 100, Bitrate: 1000, RunTimeTicks: 100, Container: "mkv", Path: "/a/b.mkv",
		MediaStreams: []mediaStream{{Type: "Video", Codec: "hevc", Width: 3840, Height: 1608, VideoRange: "HDR 10", BitDepth: 10, AverageFrameRate: 25}},
	}}
	changed := []mediaSource{{
		Size: 200, Bitrate: 1000, RunTimeTicks: 100, Container: "mkv", Path: "/a/b.mkv",
		MediaStreams: base[0].MediaStreams,
	}}
	if mediaFingerprint(base) == mediaFingerprint(changed) {
		t.Fatal("fingerprint should change when size changes")
	}
	if pathHashOf(base) != pathHashOf(changed) {
		t.Fatal("path hash should not change when path is the same")
	}
	if qualityFromSources(base) != "2160p HDR10 H265" {
		t.Fatalf("qualityFromSources = %q", qualityFromSources(base))
	}
}

func testScanEntry(srcs []mediaSource) scanEntry {
	return scanEntry{
		Lib:     50791,
		FP:      mediaFingerprint(srcs),
		PH:      pathHashOf(srcs),
		Q:       internQuality(qualityFromSources(srcs)),
		Size:    sourceSize(srcs),
		Bitrate: sourceBitrate(srcs),
	}
}

func testScanSource(size int64, path string, withStreams bool) mediaSource {
	m := mediaSource{Size: size, Bitrate: 1000, RunTimeTicks: 100, Container: "mkv", Path: path}
	if withStreams {
		m.MediaStreams = []mediaStream{{Type: "Video", Codec: "hevc", Width: 3840, Height: 1608, VideoRange: "HDR 10", BitDepth: 10, AverageFrameRate: 25}}
	}
	return m
}

func TestClassifyScanChangeMetadataOnly(t *testing.T) {
	// 入库时还没探测出视频流，之后补全了媒体信息：大小没变，不应通知。
	old := testScanEntry([]mediaSource{testScanSource(100, "/a/b.mkv", false)})
	cur := testScanEntry([]mediaSource{testScanSource(100, "/a/b.mkv", true)})
	if old.Q != "" || cur.Q == "" {
		t.Fatalf("test setup wrong: old.Q=%q cur.Q=%q", old.Q, cur.Q)
	}
	if got := classifyScanChange(old, cur); got != scanNoChange {
		t.Fatalf("metadata fill classified as %v, want scanNoChange", got)
	}
}

func TestClassifyScanChangeOldIncomplete(t *testing.T) {
	// 旧基线没有媒体信息，即使大小不同也无法确认是覆盖（可能是两次补全），静默更新基线。
	old := testScanEntry([]mediaSource{testScanSource(100, "/a/b.mkv", false)})
	cur := testScanEntry([]mediaSource{testScanSource(200, "/a/b.mkv", true)})
	if got := classifyScanChange(old, cur); got != scanNoChange {
		t.Fatalf("old incomplete classified as %v, want scanNoChange", got)
	}
}

func TestClassifyScanChangeDeferUntilMediaReady(t *testing.T) {
	// 真实同名覆盖，旧基线信息完整，但新文件的媒体信息还没探测完：先等。
	old := testScanEntry([]mediaSource{testScanSource(100, "/a/b.mkv", true)})
	curMissing := testScanEntry([]mediaSource{testScanSource(200, "/a/b.mkv", false)})
	if got := classifyScanChange(old, curMissing); got != scanDefer {
		t.Fatalf("missing new media info classified as %v, want scanDefer", got)
	}
	// 下一轮扫描新媒体信息补齐后，与旧基线比较，确认覆盖。
	curReady := testScanEntry([]mediaSource{testScanSource(200, "/a/b.mkv", true)})
	if got := classifyScanChange(old, curReady); got != scanOverwrite {
		t.Fatalf("ready overwrite classified as %v, want scanOverwrite", got)
	}
}

func TestClassifyScanChangeSize(t *testing.T) {
	old := testScanEntry([]mediaSource{testScanSource(100, "/a/b.mkv", true)})
	sameSize := testScanEntry([]mediaSource{testScanSource(100, "/a/b.mkv", true)})
	if got := classifyScanChange(old, sameSize); got != scanNoChange {
		t.Fatalf("identical entries classified as %v, want scanNoChange", got)
	}
	bigger := testScanEntry([]mediaSource{testScanSource(200, "/a/b.mkv", true)})
	if got := classifyScanChange(old, bigger); got != scanOverwrite {
		t.Fatalf("bigger file classified as %v, want scanOverwrite", got)
	}
}

func oldSourceWithVideoRange(vr string) []mediaSource {
	m := testScanSource(100, "/a/b.mkv", true)
	m.MediaStreams[0].VideoRange = vr
	return []mediaSource{m}
}

func TestClassifyScanChangePathAndMetadataCorrection(t *testing.T) {
	old := testScanEntry([]mediaSource{testScanSource(100, "/a/b.mkv", true)})
	// 路径变了（同时文件也变了）→ 交给 version_changed。
	moved := testScanEntry([]mediaSource{testScanSource(200, "/a/c.mkv", true)})
	if got := classifyScanChange(old, moved); got != scanPathChanged {
		t.Fatalf("path change classified as %v, want scanPathChanged", got)
	}
	// 同一路径、同样大小，但视频范围从 HDR10 变成 SDR（仅元数据修正）→ 不通知。
	corrected := testScanEntry(oldSourceWithVideoRange("SDR"))
	if got := classifyScanChange(old, corrected); got != scanNoChange {
		t.Fatalf("metadata correction classified as %v, want scanNoChange", got)
	}
}
