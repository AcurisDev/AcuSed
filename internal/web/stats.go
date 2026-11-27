package web

import (
	"context"
	"runtime"
	"time"

	"github.com/acurisdev/acused/internal/msg"
)

// TypeSysStats는 엔진 자원 사용량 메시지다(모니터 머리글의 "CPU · 메모리" 표시).
const TypeSysStats = "sys_stats"

// SysStats는 엔진 프로세스의 CPU·메모리다. CPUPercent는 top과 같은 "코어 하나 기준"(코어 2개면 최대 200).
// SysCPUPercent는 기기 전체 CPU 사용률(0~100, 모든 코어 평균) — 리눅스에서만, 모르면 -1.
// RSSPeak이면 RSSMB는 현재값이 아니라 최댓값이다(맥은 현재 RSS를 CGO 없이 못 읽는다).
type SysStats struct {
	msg.Base
	CPUPercent    float64 `json:"cpu_percent"`
	Cores         int     `json:"cores"`
	RSSMB         float64 `json:"rss_mb"`
	RSSPeak       bool    `json:"rss_peak,omitempty"`
	SysCPUPercent float64 `json:"sys_cpu_percent"`
}

// RunStats는 ctx가 끝날 때까지 interval마다 자원 사용량을 재 허브로 보낸다(블록 없음, 가벼움).
func RunStats(ctx context.Context, hub *Hub, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	prevCPU, prevWall := processCPUTime(), time.Now()
	prevSysBusy, prevSysTotal, sysOK := systemCPUTicks()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			cpu := processCPUTime()
			wall := now.Sub(prevWall)
			s := SysStats{Base: base(TypeSysStats, hub.streamTs()), Cores: runtime.NumCPU(), SysCPUPercent: -1}
			if wall > 0 {
				s.CPUPercent = 100 * float64(cpu-prevCPU) / float64(wall)
			}
			s.RSSMB, s.RSSPeak = residentMB()
			if busy, total, ok := systemCPUTicks(); ok && sysOK && total > prevSysTotal {
				s.SysCPUPercent = 100 * float64(busy-prevSysBusy) / float64(total-prevSysTotal)
				prevSysBusy, prevSysTotal = busy, total
			} else if ok {
				prevSysBusy, prevSysTotal, sysOK = busy, total, true
			}
			prevCPU, prevWall = cpu, now
			hub.Publish(s)
		}
	}
}
