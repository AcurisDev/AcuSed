// Command acu-sed-smoke — end-to-end 스모크 러너(Phase 1 마감).
// FileSource → input 루프 → RingBuffer → sed.Run(dummy|onnx) → sed_score → detect 스테이지 → event_output.
// context 취소 + Runner.Wait 합류로 graceful 종료(강제 종료 없음). 기본 빌드는 CGO-free(dummy),
// onnx 백엔드는 -tags onnx에서만.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/acuris/pytogo/internal/audio"
	"github.com/acuris/pytogo/internal/config"
	"github.com/acuris/pytogo/internal/detect"
	"github.com/acuris/pytogo/internal/msg"
	"github.com/acuris/pytogo/internal/rt"
	"github.com/acuris/pytogo/internal/sed"
	"github.com/acuris/pytogo/internal/segment"
	"github.com/acuris/pytogo/internal/speech"
)

// pipelineOpts는 runPipeline 입력이다(src/model은 주입 → 테스트에서 stub 사용, CGO-free).
type pipelineOpts struct {
	settings        config.Settings
	src             audio.Source
	model           sed.Model
	detectCfg       detect.EventDetectionConfig
	maxWindows      int
	pollSleep       time.Duration
	onEvent         func(msg.Message) // 이벤트 sink(JSONL/log); nil 허용
	enableSpeechFsm bool              // GD-029/031: 기본 off. on이면 sed_score를 fan-out해 Speech FSM도 구동.
	speechCfg       speech.Config
	segmentCfg      segment.Config // GD-032~036: segment_cmd 소비자(추출·WAV 저장). OutputDir="" → pid 기반 임시 dir.
}

// pipelineResult는 실행 요약이다.
type pipelineResult struct {
	SedScores        int
	ClassEvents      int
	SeverityChanges  int
	SeverityStatuses int
	YamnetScores     int
	SegmentCmds      int
	FinalSeverity    string
	SystemEvents     []rt.SystemEvent
	Drops            map[string]rt.DropMetrics
}

// runPipeline은 파이프라인을 조립·실행하고 요약을 반환한다.
// sed(maxWindows)와 detect(maxSteps=maxWindows)가 각각 완료되면 전체를 graceful 종료한다.
func runPipeline(parent context.Context, opts pipelineOpts) pipelineResult {
	w := rt.Build(opts.settings)
	runner := rt.NewRunner(w.Bus)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	var mu sync.Mutex
	var events []msg.Message

	// Supervisor = SystemBus의 유일 소비자(GD-041). 치명 이벤트(AUDIO_FATAL / 코어 스테이지 THREAD_DIED)
	// 시 cancel을 1회 호출해 graceful shutdown을 트리거한다(강제 종료 없음, GD-042). 관측 이벤트는
	// 스냅샷으로 노출한다(버스를 2차 소비하지 않음).
	sup := rt.NewSupervisor(rt.DefaultSupervisorConfig(), cancel)

	collectEvent := func(m msg.Message) {
		mu.Lock()
		events = append(events, m)
		mu.Unlock()
		if opts.onEvent != nil {
			opts.onEvent(m)
		}
	}

	// audio input 루프(ctx 취소까지). AudioEvent → rt.SystemEvent 어댑트.
	runner.Go(ctx, "audio_input", func(ctx context.Context) error {
		sink := func(e audio.AudioEvent) {
			w.Bus.Emit(rt.SystemEvent{Kind: rt.SystemEventKind(e.Kind), StreamTs: e.StreamTs, Detail: e.Detail, ThreadName: "audio_input"})
		}
		return audio.RunInput(ctx, w.Ring, opts.src, sink, audio.DefaultRetryPolicy(), "audio_input")
	})

	// SED가 쓰는 sed_score 대상: 기본은 w.SedScore에 직접(detect가 유일 소비자, 오늘과 동일 경로).
	// Speech FSM 활성화 시에만 raw 큐 + tee로 fan-out한다(GD-029) — detect 소비 경로/parity는 불변.
	sedOut := w.SedScore
	var speechIn *rt.Queue[msg.SedScore]
	if opts.enableSpeechFsm {
		raw := rt.NewQueue[msg.SedScore](
			rt.Spec{Name: "sed_score_raw", Maxsize: opts.settings.SedScoreQueueMaxsize, Policy: rt.DropOld},
			rt.WithMetrics(w.Metrics), rt.WithSystemEventSink(w.Bus.Sink()),
		)
		speechIn = rt.NewQueue[msg.SedScore](
			rt.Spec{Name: "sed_score_speech", Maxsize: opts.settings.SedScoreQueueMaxsize, Policy: rt.DropOld},
			rt.WithMetrics(w.Metrics), rt.WithSystemEventSink(w.Bus.Sink()),
		)
		sedOut = raw
		runner.Go(ctx, "sed_score_tee", func(ctx context.Context) error {
			return rt.RunTee(ctx, raw, []*rt.Queue[msg.SedScore]{w.SedScore, speechIn},
				func(m msg.SedScore) float64 { return m.StreamTs }, opts.pollSleep, "sed_score_tee")
		})
	}

	// SED + detect(+speech)는 작업 스테이지: 전부 끝나면 종료 신호.
	// detect 스테이지가 (fan-out 여부와 무관히) w.SedScore의 유일 소비자다(훔치지 않음).
	var sedFrames int
	var work sync.WaitGroup
	workCount := 2
	if opts.enableSpeechFsm {
		workCount = 3
	}
	work.Add(workCount)
	runner.Go(ctx, "sed", func(ctx context.Context) error {
		defer work.Done()
		return sed.Run(ctx, w.Ring, opts.model, sedOut, sed.Params{
			WindowSeconds:  opts.settings.SedWindowSeconds,
			HopSeconds:     opts.settings.SedHopSeconds,
			ScoreTimestamp: opts.settings.SedScoreTimestamp,
			PollSleep:      opts.pollSleep,
			MaxWindows:     opts.maxWindows,
			ThreadName:     "sed",
			OnSystemEvent:  w.Bus.Emit,
		})
	})
	runner.Go(ctx, "detect", func(ctx context.Context) error {
		defer work.Done()
		n, err := detect.RunStage(ctx, w.SedScore, w.EventOutput, detect.StageParams{
			Config:        opts.detectCfg,
			PollTimeout:   opts.pollSleep,
			MaxSteps:      opts.maxWindows,
			ThreadName:    "event_detection",
			OnSystemEvent: w.Bus.Emit,
		})
		mu.Lock()
		sedFrames = n
		mu.Unlock()
		return err
	})
	if opts.enableSpeechFsm {
		runner.Go(ctx, "speech", func(ctx context.Context) error {
			defer work.Done()
			_, err := speech.RunStage(ctx, speechIn, w.SegmentCmd, speech.StageParams{
				Config:        opts.speechCfg,
				PollTimeout:   opts.pollSleep,
				MaxSteps:      opts.maxWindows,
				ThreadName:    "speech_fsm",
				OnSystemEvent: w.Bus.Emit,
			})
			return err
		})
	}

	// event_output 소비자.
	runner.Go(ctx, "event_consumer", func(ctx context.Context) error {
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case m := <-w.EventOutput.C():
				collectEvent(m)
			}
		}
	})

	// segment_cmd 소비자 = 실제 Segment Extractor 스테이지(GD-032~036). Speech FSM이 발행한 명령을
	// RingBuffer에서 추출해 원자적 WAV로 저장하고 Notifier로 알린다. 기본 러너는 CollectorNotifier로
	// 집계만 한다(ZeroMQ PUSH는 -tags zmq에서만). Speech FSM 비활성이면 큐가 비어 idle.
	segCfg := opts.segmentCfg
	if segCfg.SampleRateHz == 0 {
		segCfg = segment.DefaultConfig()
		segCfg.OutputDir = opts.segmentCfg.OutputDir
	}
	if segCfg.OutputDir == "" {
		segCfg.OutputDir = filepath.Join(os.TempDir(), fmt.Sprintf("acu_segments_%d", os.Getpid()))
	}
	segNotifier := &segment.CollectorNotifier{}
	runner.Go(ctx, "segment_extractor", func(ctx context.Context) error {
		_, err := segment.RunStage(ctx, w.SegmentCmd, w.Ring, segNotifier, segment.StageParams{
			Config:        segCfg,
			PollTimeout:   opts.pollSleep,
			ThreadName:    "segment_extractor",
			OnSystemEvent: w.Bus.Emit,
		})
		return err
	})

	// SystemBus 소비자 = Supervisor(유일 소비자). 치명 이벤트면 cancel()로 graceful shutdown 트리거.
	runner.Go(ctx, "supervisor", func(ctx context.Context) error {
		return sup.Run(ctx, w.Bus)
	})

	// sed+detect 완료 → 취소 → 나머지 stage 합류.
	go func() { work.Wait(); cancel() }()
	runner.Wait()

	// 취소 후 event_output/segment_cmd/버스에 남은 항목 배출(소비자가 놓친 것).
	for {
		m, ok := w.EventOutput.TryGet()
		if !ok {
			break
		}
		collectEvent(m)
	}
	// 취소 시점에 큐에 남았던 segment_cmd는 추출 스테이지가 못 잡았을 수 있으므로 여기서 동기 추출한다
	// (집계 결정성). ctx는 이미 취소됐으니 미래 대기 없는 별도 background로 처리(링은 정적).
	for {
		m, ok := w.SegmentCmd.TryGet()
		if !ok {
			break
		}
		if cmd, ok := m.(msg.SegmentCmd); ok {
			if sf, err := segment.Extract(context.Background(), cmd, w.Ring, segCfg); err == nil {
				_ = segNotifier.Notify(sf)
			}
		}
	}
	// 취소 후 버스에 남은 시스템 이벤트는 Supervisor가 배수해 스냅샷에 반영한다(단일 소비자 유지).
	sup.Drain(w.Bus)

	// 요약 집계. SedScores = detect가 처리한 프레임 수(= 소비한 sed_score 수).
	// SegmentCmds = 실제로 추출·저장된 세그먼트 수(Segment Extractor가 소비하므로 event_output엔 안 흐름).
	// SystemEvents = Supervisor가 관측한 이벤트 스냅샷.
	res := pipelineResult{FinalSeverity: "NORMAL", Drops: w.Metrics.Snapshot(), SystemEvents: sup.Snapshot().Events, SedScores: sedFrames, SegmentCmds: segNotifier.Count()}
	for _, m := range events {
		switch v := m.(type) {
		case msg.ClassEvent:
			res.ClassEvents++
		case msg.SeverityChange:
			res.SeverityChanges++
			res.FinalSeverity = v.NewLevel
		case msg.SeverityStatus:
			res.SeverityStatuses++
		case msg.YamnetScores:
			res.YamnetScores++
		}
	}
	return res
}

func main() {
	source := flag.String("source", "file", "input source: file (WAV replay) | live (mic capture, needs -tags live)")
	wavPath := flag.String("wav", "", "input WAV file (16kHz mono/stereo, PCM16 or float32) — source=file")
	device := flag.String("device", "", "capture device id/name (source=live; empty=default)")
	captureRate := flag.Int("capture-rate", 48000, "capture sample rate (source=live; resampled to 16k)")
	captureChannels := flag.Int("capture-channels", 1, "capture channels (source=live; downmixed to mono)")
	captureDtype := flag.String("capture-dtype", "int16", "capture dtype: int16 | float32 (source=live)")
	backend := flag.String("backend", "dummy", "SED backend: dummy | onnx | logmel-onnx (onnx/logmel-onnx need -tags onnx)")
	modelPath := flag.String("model", "", "ONNX model path (backend=onnx: waveform / logmel-onnx: CNN-only)")
	classMap := flag.String("class-map", "", "class map CSV path (backend=onnx)")
	cfgPath := flag.String("config", "", "event_detection.yaml path (empty = default, no categories)")
	numSamples := flag.Int("expected-num-samples", 15360, "ONNX fixed input length (backend=onnx)")
	forceBatch := flag.Bool("force-batch-dim", true, "feed ONNX as (1,N) (backend=onnx)")
	aggregation := flag.String("aggregation", "max", "ONNX time-axis aggregation: max | mean")
	ringSeconds := flag.Float64("ring-buffer-seconds", 0, "ring buffer capacity seconds (0 = settings default)")
	maxWindows := flag.Int("max-windows", 20, "stop after this many SED windows / detect steps")
	blockSize := flag.Int("block-size", 1024, "input block size (frames)")
	outPath := flag.String("out", "", "write events as JSONL to this file (default: log)")
	enableSpeechFsm := flag.Bool("enable-speech-fsm", false, "run Speech FSM stage alongside detect (GD-029/031; fans sed_score out to a second consumer)")
	segmentDir := flag.String("segment-dir", "", "output dir for extracted speech segment WAVs (empty = temp dir; Segment Extractor, GD-032~036)")
	timeout := flag.Duration("timeout", 30*time.Second, "safety timeout")
	flag.Parse()

	settings := config.Default()
	if *ringSeconds > 0 {
		settings.RingBufferSeconds = *ringSeconds
	}

	model, err := newModel(modelSpec{
		Backend:            *backend,
		ModelPath:          *modelPath,
		ClassMapPath:       *classMap,
		ExpectedNumSamples: *numSamples,
		ForceBatchDim:      *forceBatch,
		Aggregation:        *aggregation,
		HopSeconds:         settings.SedHopSeconds,
		SampleRateHz:       settings.AudioSampleRateHz,
	})
	if err != nil {
		log.Fatalf("acu-sed-smoke: backend: %v", err)
	}

	detectCfg := detect.DefaultConfig()
	if *cfgPath != "" {
		detectCfg, err = detect.LoadConfigFromYAML(*cfgPath)
		if err != nil {
			log.Fatalf("acu-sed-smoke: load config: %v", err)
		}
	}

	// 입력 소스 선택: file(WAV 리플레이) 또는 live(mic 캡처, -tags live).
	var src audio.Source
	if *source == "live" {
		src, err = newLiveSource(captureSpec{
			Device: *device, CaptureRateHz: *captureRate, Channels: *captureChannels,
			Dtype: *captureDtype, BlockSize: *blockSize,
		})
		if err != nil {
			log.Fatalf("acu-sed-smoke: live source: %v", err)
		}
		log.Printf("acu-sed-smoke: live capture rate=%d ch=%d dtype=%s → 16k mono (실시간 캡처 타이밍이 구동)",
			*captureRate, *captureChannels, *captureDtype)
	} else {
		if *wavPath == "" {
			log.Fatal("acu-sed-smoke: -wav is required for source=file")
		}
		fsrc, ferr := audio.NewFileSourceFromWAV(*wavPath, settings.AudioSampleRateHz, *blockSize)
		if ferr != nil {
			log.Fatalf("acu-sed-smoke: %v", ferr)
		}
		// 파일 리플레이는 realtime 페이싱이 없어 즉시 링을 채운다 → ring < 파일길이면 오버플로로
		// 초반 오디오가 유실되고 SED가 resync·윈도우 스킵을 한다. 경고로 surface(강제 종료 아님).
		if dur := fsrc.DurationSeconds(); settings.RingBufferSeconds < dur {
			log.Printf("acu-sed-smoke: WARNING ring-buffer-seconds=%.1f < wav duration=%.1f — 초반 오디오 유실/윈도우 스킵 가능. --ring-buffer-seconds를 %.0f 이상으로.",
				settings.RingBufferSeconds, dur, dur+1)
		}
		src = fsrc
	}

	// 이벤트 sink: --out JSONL 또는 로그.
	var onEvent func(msg.Message)
	if *outPath != "" {
		f, ferr := os.Create(*outPath)
		if ferr != nil {
			log.Fatalf("acu-sed-smoke: open out: %v", ferr)
		}
		defer f.Close()
		bw := bufio.NewWriter(f)
		defer bw.Flush()
		enc := json.NewEncoder(bw)
		var em sync.Mutex
		onEvent = func(m msg.Message) {
			em.Lock()
			_ = enc.Encode(m)
			em.Unlock()
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	res := runPipeline(ctx, pipelineOpts{
		settings: settings, src: src, model: model, detectCfg: detectCfg,
		maxWindows: *maxWindows, pollSleep: 5 * time.Millisecond, onEvent: onEvent,
		enableSpeechFsm: *enableSpeechFsm, speechCfg: speech.DefaultConfig(),
		segmentCfg: func() segment.Config { c := segment.DefaultConfig(); c.OutputDir = *segmentDir; return c }(),
	})

	log.Printf("acu-sed-smoke done: backend=%s sed_score=%d class_event=%d severity_change=%d severity_status=%d yamnet_scores=%d segment_cmd=%d final_severity=%s",
		*backend, res.SedScores, res.ClassEvents, res.SeverityChanges, res.SeverityStatuses, res.YamnetScores, res.SegmentCmds, res.FinalSeverity)
	for name, d := range res.Drops {
		if d.DroppedNew > 0 || d.DroppedOld > 0 {
			log.Printf("  drop[%s]: new=%d old=%d", name, d.DroppedNew, d.DroppedOld)
		}
	}
	for _, ev := range res.SystemEvents {
		log.Printf("  system_event: kind=%s ts=%.3f detail=%v", ev.Kind, ev.StreamTs, ev.Detail)
	}
}
