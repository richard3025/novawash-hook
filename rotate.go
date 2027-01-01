package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// rotateWriter 按大小滚动写日志：
//
//	novawash-hook.log      当前文件
//	novawash-hook.log.1    上一份
//
// 当前文件写满 maxSize 后：删除 .1，把当前重命名为 .1，再新建当前文件。
// 因此磁盘占用上限 = 2 * maxSize，永远保留最新的 2 * maxSize。
type rotateWriter struct {
	mu      sync.Mutex
	path    string
	maxSize int64
	file    *os.File
	size    int64
}

func newRotateWriter(path string, maxSize int64) (*rotateWriter, error) {
	if maxSize <= 0 {
		maxSize = 5 << 20
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	w := &rotateWriter{path: path, maxSize: maxSize}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *rotateWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.file = f
	w.size = st.Size()
	return nil
}

func (w *rotateWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}

	// 单条就超过上限：直接截断到上限，避免无限增长
	if int64(len(p)) > w.maxSize {
		p = p[:w.maxSize]
	}

	if w.size+int64(len(p)) > w.maxSize {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}

	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rotateWriter) rotateLocked() error {
	if w.file != nil {
		_ = w.file.Sync()
		_ = w.file.Close()
		w.file = nil
	}
	backup := w.path + ".1"
	_ = os.Remove(backup)                 // 丢弃最旧的一份
	if err := os.Rename(w.path, backup); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("rename log: %w", err)
	}
	w.size = 0
	return w.open()
}

// Close 关闭当前文件。
func (w *rotateWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}
