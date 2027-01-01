package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotateKeepsTwoFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	w, err := newRotateWriter(path, 1024) // 1KB 便于测试
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	line := strings.Repeat("x", 99) + "\n" // 100 字节
	for i := 0; i < 30; i++ {              // 写 3000 字节，应触发多次滚动
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()

	cur, err := os.Stat(path)
	if err != nil {
		t.Fatal("当前日志不存在")
	}
	if cur.Size() > 1024 {
		t.Fatalf("当前日志超过上限: %d", cur.Size())
	}
	old, err := os.Stat(path + ".1")
	if err != nil {
		t.Fatal("滚动文件不存在")
	}
	if old.Size() > 1024 {
		t.Fatalf(".1 超过上限: %d", old.Size())
	}
	// 只有两个文件，没有 .2
	if _, err := os.Stat(path + ".2"); !os.IsNotExist(err) {
		t.Fatal("不应出现 .2")
	}
	t.Logf("当前 %d 字节，.1 %d 字节，只保留两份", cur.Size(), old.Size())
}
