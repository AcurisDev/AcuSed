// Command acu-sed-smoke — bounded end-to-end 스모크 러너(Phase 1 마감 + Phase 2 배선 확인).
// FileSource/LiveSource → sed(dummy|onnx) → detect → (+speech → segment) → supervisor.
// 조립·수명주기는 internal/app.Run이 담당(생산 러너 cmd/acu-sed와 공유). smoke 전용 특성은
// --max-windows(bounded 종료)·--timeout·--out(JSONL). 기본 빌드는 CGO-free(dummy),
// onnx 백엔드는 -tags onnx, live 캡처는 -tags live에서만.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"time"

	"github.com/milesgo/acused/internal/app"
	"github.com/milesgo/acused/internal/asr"
	"github.com/milesgo/acused/internal/audio"
	"github.com/milesgo/acused/internal/config"
	"github.com/milesgo/acused/internal/detect"
	"github.com/milesgo/acused/internal/msg"
	"github.com/milesgo/acused/internal/segment"
	"github.com/milesgo/acused/internal/speech"
)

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
	screamHead := flag.String("scream-head", "", "scream head ONNX path (backend=onnx; YAMNet emb→head→__scream_head__ 합성 스코어 가산. 미지정=off, GD-076)")
	cfgPath := flag.String("config", "", "event_detection.yaml path (empty = default, no categories)")
	numSamples := flag.Int("expected-num-samples", 15360, "ONNX fixed input length (backend=onnx)")
	forceBatch := flag.Bool("force-batch-dim", true, "feed ONNX as (1,N) (backend=onnx)")
	aggregation := flag.String("aggregation", "max", "ONNX time-axis aggregation: max | mean")
	ringSeconds := flag.Float64("ring-buffer-seconds", 0, "ring buffer capacity seconds (0 = settings default)")
	maxWindows := flag.Int("max-windows", 20, "stop after this many SED windows / detect steps (bounded smoke)")
	blockSize := flag.Int("block-size", 1024, "input block size (frames)")
	outPath := flag.String("out", "", "write events as JSONL to this file (default: log)")
	logEvents := flag.Bool("log-events", false, "print class_event/severity_change/asr_result + ASR progress to console as they happen (GD-066; combinable with --out)")
	logVerbose := flag.Bool("log-verbose", false, "with --log-events: also print per-frame severity_status/yamnet_scores (heartbeat, GD-067)")
	enableSpeechFsm := flag.Bool("enable-speech-fsm", false, "run Speech FSM stage alongside detect (GD-029/031; fans sed_score out to a second consumer)")
	enableAsr := flag.Bool("enable-asr", false, "run ASR stage (detect forwards human_speech class_event → asr_trigger; GD-048~052)")
	asrBackend := flag.String("asr-backend", "dummy", "ASR backend: dummy | onnx (onnx needs -tags onnx; OnnxNemoAsrModel mel→ONNX→top-K, GD-061~065)")
	asrModelPath := flag.String("asr-model", "", "ASR ONNX model path (asr-backend=onnx; empty = OnnxNemoConfig default)")
	asrLabels := flag.String("asr-labels", "", "ASR labels JSON path (asr-backend=onnx; empty = sidecar <stem>.labels.json)")
	segmentDir := flag.String("segment-dir", "", "output dir for extracted speech segment WAVs (empty = temp dir; Segment Extractor, GD-032~036)")
	timeout := flag.Duration("timeout", 30*time.Second, "safety timeout")
	flag.Parse()

	settings := config.Default()
	if *ringSeconds > 0 {
		settings.RingBufferSeconds = *ringSeconds
	}

	model, err := app.NewModel(app.ModelSpec{
		Backend:            *backend,
		ModelPath:          *modelPath,
		ClassMapPath:       *classMap,
		ExpectedNumSamples: *numSamples,
		ForceBatchDim:      *forceBatch,
		Aggregation:        *aggregation,
		HopSeconds:         settings.SedHopSeconds,
		SampleRateHz:       settings.AudioSampleRateHz,
		ScreamHeadPath:     *screamHead,
	})
	if err != nil {
		log.Fatalf("acu-sed-smoke: backend: %v", err)
	}

	// --config 하나로 detect + speech_fsm + asr을 모두 로드한다(GD-071). detect는 parity
	// 경로의 로더가, Go 확장 섹션은 각 소비자 패키지의 로더가 읽는다. 섹션이 없으면 기본값.
	detectCfg := detect.DefaultConfig()
	speechCfg := speech.DefaultConfig()
	asrCfg, asrPrepCfg := asr.DefaultConfig(), asr.DefaultPreprocessConfig()
	if *cfgPath != "" {
		detectCfg, err = detect.LoadConfigFromYAML(*cfgPath)
		if err != nil {
			log.Fatalf("acu-sed-smoke: load config: %v", err)
		}
		speechCfg, err = speech.LoadFromYAML(*cfgPath)
		if err != nil {
			log.Fatalf("acu-sed-smoke: load speech config: %v", err)
		}
		asrCfg, asrPrepCfg, err = asr.LoadFromYAML(*cfgPath)
		if err != nil {
			log.Fatalf("acu-sed-smoke: load asr config: %v", err)
		}
	}

	// ASR 모델(tag 팩토리, GD-064): 기본 dummy(nil → app이 DummyAsrModel). --asr-backend onnx면
	// OnnxNemoAsrModel(=-tags onnx 필요). enable-asr가 아니면 구성하지 않는다.
	var asrModel asr.AsrModel
	if *enableAsr && *asrBackend != "" && *asrBackend != "dummy" {
		asrModel, err = app.NewAsrModel(app.AsrModelSpec{
			Backend:      *asrBackend,
			ModelPath:    *asrModelPath,
			LabelsPath:   *asrLabels,
			SampleRateHz: settings.AudioSampleRateHz,
		})
		if err != nil {
			log.Fatalf("acu-sed-smoke: asr backend: %v", err)
		}
	}

	// 입력 소스 선택: file(WAV 리플레이) 또는 live(mic 캡처, -tags live).
	var src audio.Source
	if *source == "live" {
		src, err = app.NewLiveSource(app.CaptureSpec{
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

	// 이벤트 sink: --out(JSONL 파일)과 --log-events(콘솔)는 독립·병용 가능 — 둘 다 주면 둘 다 fan-out.
	// app.Run이 OnEvent를 직렬화 호출하므로(GD-066) 여기서 자체 락은 불필요.
	var sinks []func(msg.Message)
	if *outPath != "" {
		f, ferr := os.Create(*outPath)
		if ferr != nil {
			log.Fatalf("acu-sed-smoke: open out: %v", ferr)
		}
		defer f.Close()
		bw := bufio.NewWriter(f)
		defer bw.Flush()
		enc := json.NewEncoder(bw)
		sinks = append(sinks, func(m msg.Message) { _ = enc.Encode(m) })
	}
	console := *logEvents || *logVerbose
	if console {
		sinks = append(sinks, func(m msg.Message) {
			if line, show := app.FormatEventLine(m, *logVerbose); show {
				log.Print(line)
			}
		})
	}
	var onEvent func(msg.Message)
	if len(sinks) > 0 {
		onEvent = func(m msg.Message) {
			for _, s := range sinks {
				s(m)
			}
		}
	}

	// ASR 진행 상황(GD-067): 설계상 대기 구간에 콘솔이 죽어 보이는 문제 해소. log.Print는 goroutine-safe.
	var onAsrStatus func(string, float64, float64)
	if console && *enableAsr {
		onAsrStatus = func(state string, segStart, segLatest float64) {
			log.Printf("asr[%s] seg=[%.2f,%.2f]", state, segStart, segLatest)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	res := app.Run(ctx, app.Options{
		Settings: settings, Src: src, Model: model, DetectCfg: detectCfg,
		MaxWindows: *maxWindows, PollSleep: 5 * time.Millisecond, OnEvent: onEvent,
		EnableSpeechFsm: *enableSpeechFsm, SpeechCfg: speechCfg,
		SegmentCfg:          func() segment.Config { c := segment.DefaultConfig(); c.OutputDir = *segmentDir; return c }(),
		EnableAsr:           *enableAsr,
		AsrModel:            asrModel,
		AsrConfig:           asrCfg,
		AsrPreprocessConfig: asrPrepCfg,
		OnAsrStatus:         onAsrStatus,
	})

	log.Printf("acu-sed-smoke done: backend=%s sed_score=%d class_event=%d severity_change=%d severity_status=%d yamnet_scores=%d segment_cmd=%d asr_result=%d final_severity=%s",
		*backend, res.SedScores, res.ClassEvents, res.SeverityChanges, res.SeverityStatuses, res.YamnetScores, res.SegmentCmds, res.AsrResults, res.FinalSeverity)
	for name, d := range res.Drops {
		if d.DroppedNew > 0 || d.DroppedOld > 0 {
			log.Printf("  drop[%s]: new=%d old=%d", name, d.DroppedNew, d.DroppedOld)
		}
	}
	for _, ev := range res.SystemEvents {
		log.Printf("  system_event: kind=%s ts=%.3f detail=%v", ev.Kind, ev.StreamTs, ev.Detail)
	}
}
