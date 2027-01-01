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
