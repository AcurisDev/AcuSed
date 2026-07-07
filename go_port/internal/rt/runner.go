package rt

import (
	"context"
	"fmt"
	"sync"
)

// Runner는 goroutine stage 러너다(대응: threading_runtime.py ManagedThread + stop_event → context).
// 각 stage는 panic 시 crash 대신 THREAD_DIED SystemEvent로 승격되고, context 취소로 graceful 종료한다.
// Wait로 전 stage 합류(WaitGroup). THREAD_DIED는 Supervisor(supervisor.go)가 관측·판단한다.
// Runner 자체엔 stage 재시작 기능이 없다(graceful-shutdown-only, GD-039) — 재시작은 후속.
type Runner struct {
	bus *SystemBus
	wg  sync.WaitGroup
}

// NewRunner는 THREAD_DIED를 발행할 버스를 물고 러너를 만든다.
func NewRunner(bus *SystemBus) *Runner {
	return &Runner{bus: bus}
}

// Go는 fn을 goroutine으로 실행한다. panic → THREAD_DIED(bus.Emit) 후 반환(프로세스 유지).
// fn은 ctx 취소 시 반환해야 한다(select의 ctx.Done()). fn의 반환 에러(예: ctx.Err())는 정상 종료로 본다.
func (r *Runner) Go(ctx context.Context, name string, fn func(context.Context) error) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer func() {
			if rec := recover(); rec != nil && r.bus != nil {
				r.bus.Emit(SystemEvent{
					Kind:       ThreadDied,
					StreamTs:   0.0,
					Detail:     map[string]any{"thread": name, "panic": fmt.Sprintf("%v", rec)},
					ThreadName: name,
				})
			}
		}()
		_ = fn(ctx)
	}()
}

// Wait는 모든 stage 종료를 기다린다.
func (r *Runner) Wait() { r.wg.Wait() }
