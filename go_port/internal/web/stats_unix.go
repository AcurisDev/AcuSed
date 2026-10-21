//go:build unix

package web

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// processCPUTime은 이 프로세스가 지금까지 쓴 CPU 시간(user+sys)이다. 맥·리눅스 공통(getrusage).
func processCPUTime() time.Duration {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// residentMB는 현재 RSS(MB)다. 리눅스는 /proc/self/statm(현재값), 그 외(맥)는 getrusage 최댓값(peak=true).
func residentMB() (float64, bool) {
	if b, err := os.ReadFile("/proc/self/statm"); err == nil {
		if f := strings.Fields(string(b)); len(f) >= 2 {
			if pages, err := strconv.ParseFloat(f[1], 64); err == nil {
				return pages * float64(os.Getpagesize()) / (1 << 20), false
			}
		}
	}
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0, true
	}
	maxrss := float64(ru.Maxrss)
	if runtime.GOOS != "darwin" {
		maxrss *= 1024 // 리눅스·BSD는 KB, 맥은 바이트
	}
	return maxrss / (1 << 20), true
}

// systemCPUTicks는 기기 전체 CPU의 누적 busy/total tick이다(리눅스 /proc/stat). 없으면 ok=false.
func systemCPUTicks() (busy, total uint64, ok bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	var idle uint64
	for i, s := range f[1:] {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		total += v
		if i == 3 || i == 4 { // idle, iowait
			idle += v
		}
	}
	return total - idle, total, true
}
