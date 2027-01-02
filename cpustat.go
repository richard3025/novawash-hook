package main

// 容器 CPU 使用率采样（纯 Go 标准库读取 cgroup / procfs）
//
// 后台每 2 秒读一次容器累计 CPU 时间，维护最近约 10 秒的滑动窗口计算平均占用：
//   - 不受 /healthz 被谁调用、多久调用一次影响（Docker 自带 HEALTHCHECK 每 30s 也会打一次）
//   - 100% 表示用满 1 个 CPU 核心；同时按 cgroup 配额返回可用核数

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type cpuPoint struct {
	wall  time.Time
	usage uint64 // 累计 CPU 微秒
}

type cpuSampler struct {
	once   sync.Once
	mu     sync.Mutex
	points []cpuPoint
}

func newCPUSampler() *cpuSampler { return &cpuSampler{} }

// start 启动后台采样（幂等）。
func (c *cpuSampler) start() {
	c.once.Do(func() {
		c.tick()
		go func() {
			t := time.NewTicker(2 * time.Second)
			defer t.Stop()
			for range t.C {
				c.tick()
			}
		}()
	})
}

func (c *cpuSampler) tick() {
	usage, ok := readCPUUsageMicros()
	if !ok {
		return
	}
	now := time.Now()
	c.mu.Lock()
	c.points = append(c.points, cpuPoint{wall: now, usage: usage})
	cutoff := now.Add(-15 * time.Second)
	keep := 0
	for i, p := range c.points {
		if !p.wall.Before(cutoff) {
			keep = i
			break
		}
		keep = len(c.points)
	}
	// 至少保留最近 6 个点，避免低频调用把窗口清没
	if len(c.points)-keep < 6 && len(c.points) > 6 {
		keep = len(c.points) - 6
	}
	c.points = append([]cpuPoint(nil), c.points[keep:]...)
	c.mu.Unlock()
}

// sampleCPU 返回最近窗口的 CPU 使用百分比（100% = 1 核）和配额核数。
func (c *cpuSampler) sampleCPU() (pct float64, cores float64, ok bool) {
	cores = cpuQuotaCores()

	c.mu.Lock()
	pts := c.points
	c.mu.Unlock()
	if len(pts) < 2 {
		return 0, cores, false
	}
	first, last := pts[0], pts[len(pts)-1]
	dWall := last.wall.Sub(first.wall).Seconds()
	if dWall < 1.5 || last.usage < first.usage {
		return 0, cores, false
	}
	dCPU := float64(last.usage-first.usage) / 1e6
	return dCPU / dWall * 100, cores, true
}

// cpuQuotaCores 返回 cgroup CPU 配额核数；无配额返回 0。
func cpuQuotaCores() float64 {
	// cgroup v2: /sys/fs/cgroup/cpu.max 内容如 "max 100000" 或 "200000 100000"
	if b, err := os.ReadFile("/sys/fs/cgroup/cpu.max"); err == nil {
		f := strings.Fields(string(b))
		if len(f) >= 2 && f[0] != "max" {
			q, err1 := strconv.ParseFloat(f[0], 64)
			p, err2 := strconv.ParseFloat(f[1], 64)
			if err1 == nil && err2 == nil && p > 0 && q > 0 {
				return q / p
			}
		}
	}
	// cgroup v1
	qb, err1 := os.ReadFile("/sys/fs/cgroup/cpu/cpu.cfs_quota_us")
	pb, err2 := os.ReadFile("/sys/fs/cgroup/cpu/cpu.cfs_period_us")
	if err1 == nil && err2 == nil {
		q, _ := strconv.ParseFloat(strings.TrimSpace(string(qb)), 64)
		p, _ := strconv.ParseFloat(strings.TrimSpace(string(pb)), 64)
		if q > 0 && p > 0 {
			return q / p
		}
	}
	return 0
}

func readCPUUsageMicros() (uint64, bool) {
	// cgroup v2: cpu.stat 里的 usage_usec
	if b, err := os.ReadFile("/sys/fs/cgroup/cpu.stat"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) == 2 && f[0] == "usage_usec" {
				v, err := strconv.ParseUint(f[1], 10, 64)
				return v, err == nil
			}
		}
	}
	// cgroup v1: cpuacct.usage（纳秒）
	if b, err := os.ReadFile("/sys/fs/cgroup/cpuacct/cpuacct.usage"); err == nil {
		v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
		return v / 1000, err == nil
	}
	// 回退：进程自身 CPU 时间（macOS、无 cgroup 的 Linux 等）
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, false
	}
	return uint64(ru.Utime.Nano()+ru.Stime.Nano()) / 1000, true
}

// readLoadAvg 读取系统 1 分钟平均负载（仅作参考）。
func readLoadAvg() float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return -1
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return -1
	}
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return -1
	}
	return v
}
