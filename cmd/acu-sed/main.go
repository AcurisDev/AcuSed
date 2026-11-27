// Command acu-sed — 생산 entrypoint(신규 설계, 포팅 아님 — Python엔 통합 러너 없음).
// 조립·수명주기는 internal/app.Run이 담당하고, 이 main은 얇게 유지한다: 플래그 파싱 →
// signal.NotifyContext(SIGINT/SIGTERM)로 root context → backend/source/notifier 팩토리(tag 격리) →
// app.Run → Result → exit code(os.Exit는 여기서 1회만).
//
// 종료 트리거 3소스가 하나의 context cancel로 수렴한다(강제 종료 없음, GD-043):
//
//	① OS 시그널(SIGINT/SIGTERM) → root cancel,
//	② Supervisor 치명 이벤트(AUDIO_FATAL / 코어 스테이지 THREAD_DIED) → 내부 cancel(GD-042),
//	③ (bounded) 작업 완료 — 생산 러너는 unbounded 기본이라 보통 ①/②로 종료.
//
// Exit code(GD-044): 정상/시그널 종료=0, Supervisor 치명 shutdown=1(Result.ShutdownTriggered).
//
// 기본 빌드는 CGO-free(dummy backend, no-op/collector notifier). onnx는 -tags onnx,
// live 캡처는 -tags live, ZeroMQ PUSH는 -tags zmq에서만 링크된다.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/milesgo/acused/internal/app"
	"github.com/milesgo/acused/internal/asr"
	"github.com/milesgo/acused/internal/audio"
	"github.com/milesgo/acused/internal/composite"
	"github.com/milesgo/acused/internal/config"
	"github.com/milesgo/acused/internal/detect"
	"github.com/milesgo/acused/internal/impulse"
	"github.com/milesgo/acused/internal/msg"
	"github.com/milesgo/acused/internal/normalize"
	"github.com/milesgo/acused/internal/segment"
	"github.com/milesgo/acused/internal/siren"
	"github.com/milesgo/acused/internal/speech"
	"github.com/milesgo/acused/internal/web"
)

// options는 파싱된 플래그다(run 입력). main과 테스트가 공유.
type options struct {
	source          string
	wav             string
	device          string
	captureRate     int
	captureChannels int
	captureDtype    string
	captureBackend  string
	micGain         float64
	ipncAddr        string
	captureDump     string
	backend         string
	modelPath       string
	classMap        string
	screamHead      string
	sirenDSP        bool
	gunImpulse      bool
	normalize       bool
	composite       bool
	cfgPath         string
	numSamples      int
	forceBatch      bool
	aggregation     string
	ringSeconds     float64
	blockSize       int
	outPath         string
	logEvents       bool
	logVerbose      bool
	enableSpeechFsm bool
	enableAsr       bool
	asrBackend      string
	asrModel        string
	asrLabels       string
	segmentDir      string
	zmqEndpoint     string
	zmqBind         bool
	webAddr         string
	webName         string
	webAudio        bool
	timeout         time.Duration
}

var errNoWav = errors.New("-wav is required for source=file")

func parseFlags(args []string) (options, error) {
	fs := flag.NewFlagSet("acu-sed", flag.ContinueOnError)
	var o options
	fs.StringVar(&o.source, "source", "live", "input source: live (mic capture, needs -tags live) | file (WAV replay) | ipnc (CCTV camera app plugin audio, G.711 µ-law 8k over TCP)")
	fs.StringVar(&o.ipncAddr, "ipnc-addr", audio.IpncDefaultAddr, "ipnc plugin audio address (source=ipnc; /tmp/plugin/port.conf AUDIO)")
	fs.StringVar(&o.wav, "wav", "", "input WAV file (16kHz mono/stereo, PCM16 or float32) — source=file")
	fs.StringVar(&o.device, "device", "", "capture device id/name (source=live; empty=default)")
	fs.StringVar(&o.captureDump, "capture-dump", "", "write the exact 16k mono audio the engine receives to this WAV path (diagnostics; GD-074)")
	fs.IntVar(&o.captureRate, "capture-rate", 48000, "capture sample rate (source=live; resampled to 16k)")
	fs.IntVar(&o.captureChannels, "capture-channels", 1, "capture channels (source=live; downmixed to mono)")
	fs.StringVar(&o.captureBackend, "capture-backend", "", "audio backend: auto | alsa | pulseaudio | coreaudio (source=live; Ambarella: alsa → /etc/asound.conf dmic_gain)")
	fs.Float64Var(&o.micGain, "mic-gain", 1.0, "software gain multiplier after capture adaptation, clipped to [-1,1] (source=live)")
	fs.StringVar(&o.captureDtype, "capture-dtype", "int16", "capture dtype: int16 | float32 (source=live)")
	fs.StringVar(&o.backend, "backend", "dummy", "SED backend: dummy | onnx | logmel-onnx (onnx/logmel-onnx need -tags onnx)")
	fs.StringVar(&o.modelPath, "model", "", "ONNX model path (backend=onnx: waveform / logmel-onnx: CNN-only)")
	fs.StringVar(&o.classMap, "class-map", "", "class map CSV path (backend=onnx)")
	fs.StringVar(&o.screamHead, "scream-head", "", "scream head ONNX path (backend=onnx; YAMNet emb→head→__scream_head__ 합성 스코어 가산. 미지정=off, GD-076)")
	fs.BoolVar(&o.composite, "composite", false, "add composite-event scores from the composite_events section of --config (e.g. __vehicle_crash__, 027)")
	fs.BoolVar(&o.normalize, "normalize", false, "feed the SED model a level-normalized copy when sound is above the recent noise floor (quiet sounds become clearer; silence untouched)")
	fs.BoolVar(&o.gunImpulse, "gun-impulse", false, "add the gunshot-like impulse detector score __gun_impulse__ (internal/impulse, 029; CGO-free)")
	fs.BoolVar(&o.sirenDSP, "siren-dsp", false, "add the pitch-pattern siren detector score __siren_dsp__ (internal/siren, 027; CGO-free)")
	fs.StringVar(&o.cfgPath, "config", "", "event_detection.yaml path (empty = default, no categories)")
	fs.IntVar(&o.numSamples, "expected-num-samples", 15360, "ONNX fixed input length (backend=onnx)")
	fs.BoolVar(&o.forceBatch, "force-batch-dim", true, "feed ONNX as (1,N) (backend=onnx)")
	fs.StringVar(&o.aggregation, "aggregation", "max", "ONNX time-axis aggregation: max | mean")
	fs.Float64Var(&o.ringSeconds, "ring-buffer-seconds", 0, "ring buffer capacity seconds (0 = settings default)")
	fs.IntVar(&o.blockSize, "block-size", 1024, "input block size (frames)")
	fs.StringVar(&o.outPath, "out", "", "write events as JSONL to this file (default: log)")
	fs.BoolVar(&o.logEvents, "log-events", false, "print class_event/severity_change/asr_result + ASR progress to console as they happen (GD-066; combinable with --out)")
	fs.BoolVar(&o.logVerbose, "log-verbose", false, "with --log-events: also print per-frame severity_status/yamnet_scores (heartbeat; noisy but shows the pipeline is alive, GD-067)")
	fs.BoolVar(&o.enableSpeechFsm, "enable-speech-fsm", false, "run Speech FSM + Segment Extractor stages (GD-029~037)")
	fs.BoolVar(&o.enableAsr, "enable-asr", false, "run ASR stage (detect forwards human_speech class_event → asr_trigger; GD-048~052)")
	fs.StringVar(&o.asrBackend, "asr-backend", "dummy", "ASR backend: dummy | onnx (onnx needs -tags onnx; OnnxNemoAsrModel mel→ONNX→top-K, GD-061~065)")
	fs.StringVar(&o.asrModel, "asr-model", "", "ASR ONNX model path (asr-backend=onnx; empty = OnnxNemoConfig default)")
	fs.StringVar(&o.asrLabels, "asr-labels", "", "ASR labels JSON path (asr-backend=onnx; empty = sidecar <stem>.labels.json)")
	fs.StringVar(&o.segmentDir, "segment-dir", "", "output dir for extracted speech segment WAVs (empty = temp dir)")
	fs.StringVar(&o.zmqEndpoint, "zmq-endpoint", "", "ZeroMQ PUSH endpoint for segment notify (needs -tags zmq; empty = collector)")
	fs.BoolVar(&o.zmqBind, "zmq-bind", true, "bind the ZeroMQ socket (KWS connects); false = connect (source=zmq)")
	fs.StringVar(&o.webAddr, "web", "", "serve the live browser monitor on this address, e.g. :8080 (GD-083; empty = off)")
	fs.StringVar(&o.webName, "web-name", "", "device name shown in the monitor header (empty = hostname)")
	fs.BoolVar(&o.webAudio, "web-audio", false, "with --web and --enable-speech-fsm: let the monitor play saved speech segment WAVs (off by default: privacy)")
	fs.DurationVar(&o.timeout, "timeout", 0, "safety timeout (0 = unbounded; run until signal/fatal)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	return o, nil
}

// run은 옵션으로 파이프라인을 조립·실행한다(테스트 가능 — ctx는 호출자가 준다). setup 실패는 error로 반환한다.
func run(ctx context.Context, o options) (app.Result, error) {
	settings := config.Default()
	if o.ringSeconds > 0 {
		settings.RingBufferSeconds = o.ringSeconds
	}

	model, err := app.NewModel(app.ModelSpec{
		Backend:            o.backend,
		ModelPath:          o.modelPath,
		ClassMapPath:       o.classMap,
		ScreamHeadPath:     o.screamHead,
		ExpectedNumSamples: o.numSamples,
		ForceBatchDim:      o.forceBatch,
		Aggregation:        o.aggregation,
		HopSeconds:         settings.SedHopSeconds,
		SampleRateHz:       settings.AudioSampleRateHz,
	})
	if err != nil {
		return app.Result{}, err
	}
	// --normalize: 모델(YAMNet)에만 조건부로 키운 사본을 넘긴다. 가장 안쪽에 감싸야 사이렌·순간음·복합 사건과
	// 위험 가중치용 음량은 원본을 본다.
	if o.normalize {
		model = normalize.WrapModel(model, normalize.Config{})
	}
	// --siren-dsp: 음높이 궤적 사이렌 검출기 점수를 __siren_dsp__로 더한다(027). 아래 Closer 검사보다 먼저
	// 감싸야 ONNX 세션 Close가 그대로 이어진다(siren.Model.Close가 inner로 위임).
	if o.sirenDSP {
		hop := int(settings.SedHopSeconds*float64(settings.AudioSampleRateHz) + 0.5)
		model = siren.WrapModel(model, siren.DefaultConfig(), hop)
	}
	// --gun-impulse: 날카로운 충격음(총성 모양) 점수를 __gun_impulse__로 더한다(029). composite보다 안쪽에 감싸야
	// 복합 사건(총성)이 이 점수를 성분으로 본다.
	if o.gunImpulse {
		hop := int(settings.SedHopSeconds*float64(settings.AudioSampleRateHz) + 0.5)
		model = impulse.WrapModel(model, impulse.Config{}, hop)
	}
	// --composite: 설정의 composite_events(예: 차량 사고)를 4초 창에서 묶어 합성 점수로 더한다(027).
	if o.composite {
		if o.cfgPath == "" {
			return app.Result{}, errors.New("--composite needs --config (composite_events section)")
		}
		events, cerr := composite.LoadFromYAML(o.cfgPath)
		if cerr != nil {
			return app.Result{}, cerr
		}
		if len(events) == 0 {
			return app.Result{}, fmt.Errorf("--composite: %s has no composite_events", o.cfgPath)
		}
		model = composite.WrapModel(model, events, settings.SedHopSeconds)
	}
	// ONNX 백엔드는 C++ 세션을 쥐고 있다. **닫지 않고 os.Exit하면** ORT의 정적 소멸자가
	// 이미 정리된 런타임 위에서 돌아 `mutex lock failed`로 abort한다 — 파이프라인이 정상
	// 완료했는데도 exit code가 0이 아니라 SIGABRT(2)가 되어 GD-044 계약이 깨진다(GD-074).
	// dummy 백엔드는 Closer가 아니라 no-op.
	if c, ok := model.(io.Closer); ok {
		defer func() {
			if cerr := c.Close(); cerr != nil {
				log.Printf("acu-sed: model close: %v", cerr)
			}
		}()
	}
	// 세션을 전부 닫은 뒤 ORT 환경까지 파괴해야 정적 소멸자가 abort하지 않는다.
	// defer는 LIFO라 여기서 걸면 위의 model/asrModel Close **뒤에** 실행된다.
	defer func() {
		if serr := app.ShutdownBackend(); serr != nil {
			log.Printf("acu-sed: backend shutdown: %v", serr)
		}
	}()

	// ASR 모델(tag 팩토리, GD-064): 기본 dummy(nil → app이 DummyAsrModel). --asr-backend onnx면
	// OnnxNemoAsrModel(=-tags onnx 필요). enable-asr가 아니면 구성하지 않는다.
	var asrModel asr.AsrModel
	if o.enableAsr && o.asrBackend != "" && o.asrBackend != "dummy" {
		asrModel, err = app.NewAsrModel(app.AsrModelSpec{
			Backend:      o.asrBackend,
			ModelPath:    o.asrModel,
			LabelsPath:   o.asrLabels,
			SampleRateHz: settings.AudioSampleRateHz,
		})
		if err != nil {
			return app.Result{}, err
		}
		if c, ok := asrModel.(io.Closer); ok {
			defer func() {
				if cerr := c.Close(); cerr != nil {
					log.Printf("acu-sed: asr model close: %v", cerr)
				}
			}()
		}
	}

	// --config 하나로 detect + speech_fsm + asr을 모두 로드한다(GD-071). detect는 parity
	// 경로의 로더가, Go 확장 섹션은 각 소비자 패키지의 로더가 읽는다. 섹션이 없으면 기본값.
	detectCfg := detect.DefaultConfig()
	speechCfg := speech.DefaultConfig()
	asrCfg, asrPrepCfg := asr.DefaultConfig(), asr.DefaultPreprocessConfig()
	if o.cfgPath != "" {
		detectCfg, err = detect.LoadConfigFromYAML(o.cfgPath)
		if err != nil {
			return app.Result{}, err
		}
		speechCfg, err = speech.LoadFromYAML(o.cfgPath)
		if err != nil {
			return app.Result{}, err
		}
		asrCfg, asrPrepCfg, err = asr.LoadFromYAML(o.cfgPath)
		if err != nil {
			return app.Result{}, err
		}
	}

	var src audio.Source
	switch o.source {
	case "file":
		if o.wav == "" {
			return app.Result{}, errNoWav
		}
		src, err = audio.NewFileSourceFromWAV(o.wav, settings.AudioSampleRateHz, o.blockSize)
		if err != nil {
			return app.Result{}, err
		}
	case "ipnc":
		// CCTV 제품 보드: 카메라 앱이 마이크를 독점 → 플러그인 오디오 포트에서 받는다(history 034).
		src = audio.NewIpncSource(audio.IpncConfig{Addr: o.ipncAddr, Gain: o.micGain})
		log.Printf("acu-sed: ipnc capture addr=%s gain=%.2f (G.711 µ-law 8k → 16k mono)", o.ipncAddr, o.micGain)
	default:
		src, err = app.NewLiveSource(app.CaptureSpec{
			Device: o.device, CaptureRateHz: o.captureRate, Channels: o.captureChannels,
			Dtype: o.captureDtype, BlockSize: o.blockSize, Backend: o.captureBackend, Gain: o.micGain,
		})
		if err != nil {
			return app.Result{}, err
		}
		log.Printf("acu-sed: live capture rate=%d ch=%d dtype=%s backend=%q device=%q gain=%.2f → 16k mono", o.captureRate, o.captureChannels, o.captureDtype, o.captureBackend, o.device, o.micGain)
	}

	// --capture-dump: 엔진이 **실제로 받은** 16k mono를 그대로 WAV로 남긴다(GD-074).
	// 캡처 적응(GD-068) 이후·RingBuffer 직전 지점이라 "detect가 본 소리"와 동일하다 —
	// 녹음 도구로 따로 딴 파일과 달리 AGC·다른 디바이스 설정이 끼어들지 않아, 라이브 경로와
	// 파일 경로를 직접 대조할 수 있다(017 진단의 남은 가설).
	if o.captureDump != "" {
		dumpW, derr := audio.NewStreamWAVWriter(o.captureDump, settings.AudioSampleRateHz)
		if derr != nil {
			return app.Result{}, fmt.Errorf("capture-dump: %w", derr)
		}
		defer func() {
			if cerr := dumpW.Close(); cerr != nil {
				log.Printf("acu-sed: capture-dump close: %v", cerr)
			} else {
				log.Printf("acu-sed: capture-dump wrote %s (%.2fs)",
					o.captureDump, float64(dumpW.Samples())/float64(settings.AudioSampleRateHz))
			}
		}()
		src = audio.NewDumpSource(src, dumpW)
	}

	// segment notifier: 기본 collector, -tags zmq + --zmq-endpoint면 ZmqNotifier(GD-045).
	notifier, err := app.NewNotifier(ctx, o.zmqEndpoint, o.zmqBind)
	if err != nil {
		return app.Result{}, err
	}
	defer notifier.Close()

	// 이벤트 sink: --out(JSONL 파일)과 --log-events(콘솔)는 독립·병용 가능 — 둘 다 주면 둘 다 fan-out.
	// app.Run이 OnEvent를 직렬화 호출하므로(GD-066) 여기서 자체 락은 불필요.
	var sinks []func(msg.Message)
	if o.outPath != "" {
		f, ferr := os.Create(o.outPath)
		if ferr != nil {
			return app.Result{}, ferr
		}
		defer f.Close()
		bw := bufio.NewWriter(f)
		defer bw.Flush()
		enc := json.NewEncoder(bw)
		sinks = append(sinks, func(m msg.Message) { _ = enc.Encode(m) })
	}
	console := o.logEvents || o.logVerbose
	if console {
		sinks = append(sinks, func(m msg.Message) {
			if line, show := app.FormatEventLine(m, o.logVerbose); show {
				log.Print(line)
			}
		})
	}
	// --web: 브라우저 실시간 모니터(GD-083). 같은 이벤트를 화면으로도 흘리고, 음량(sed_score)·ASR 상태·
	// 발화 세그먼트를 보조 메시지로 더한다. 모든 전달은 non-blocking(브라우저별 DROP_OLD)이라 엔진을 늦추지 않는다.
	var hub *web.Hub
	if o.webAddr != "" {
		if o.webAudio && o.segmentDir == "" {
			// app.Run의 기본 세그먼트 경로와 같게 맞춰 서버가 같은 디렉터리를 읽게 한다.
			o.segmentDir = filepath.Join(os.TempDir(), fmt.Sprintf("acu_segments_%d", os.Getpid()))
		}
		hub = web.NewHub(webDeviceName(o.webName), webMeta(o))
		srv := web.NewServer(hub, web.Config{Addr: o.webAddr, ServeAudio: o.webAudio, SegmentDir: o.segmentDir})
		if err := srv.Start(); err != nil {
			return app.Result{}, fmt.Errorf("web: %w", err)
		}
		defer func() {
			sctx, scancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer scancel()
			if serr := srv.Shutdown(sctx); serr != nil {
				log.Printf("acu-sed: web shutdown: %v", serr)
			}
		}()
		for _, u := range webURLs(srv.Addr()) {
			log.Printf("acu-sed: web monitor %s", u)
		}
		if o.webAudio && !o.enableSpeechFsm {
			log.Printf("acu-sed: --web-audio has no effect without --enable-speech-fsm (no segments are saved)")
		}
		sinks = append(sinks, func(m msg.Message) { hub.Publish(m) })
		notifier = web.NewSegmentNotifier(notifier, hub, o.webAudio)
		// 머리글의 "CPU · 메모리" 표시(2초마다). run이 끝나면 함께 멈춘다.
		statsCtx, statsCancel := context.WithCancel(ctx)
		defer statsCancel()
		go web.RunStats(statsCtx, hub, 2*time.Second)
	}

	var onEvent func(msg.Message)
	if len(sinks) > 0 {
		onEvent = func(m msg.Message) {
			for _, s := range sinks {
				s(m)
			}
		}
	}

	// ASR 진행 상황(GD-067): collect_timeout+tail_margin 동안 detect 전이가 없으면 콘솔이 조용해져
	// 멈춘 것처럼 보인다 → 상태 전이를 찍어 진행 중임을 드러낸다. log.Print는 goroutine-safe.
	var onAsrStatus func(string, float64, float64)
	if o.enableAsr && (console || hub != nil) {
		onAsrStatus = func(state string, segStart, segLatest float64) {
			if console {
				log.Printf("asr[%s] seg=[%.2f,%.2f]", state, segStart, segLatest)
			}
			if hub != nil {
				hub.Publish(web.NewAsrStatus(state, segStart, segLatest))
			}
		}
	}
	var onSedScore func(msg.SedScore)
	if hub != nil {
		onSedScore = func(sc msg.SedScore) { hub.Publish(web.NewAudioLevel(sc)) }
	}

	log.Printf("acu-sed: start backend=%s source=%s speech_fsm=%v (unbounded=%v) — SIGINT/SIGTERM으로 graceful 종료",
		o.backend, o.source, o.enableSpeechFsm, o.timeout == 0)

	res := app.Run(ctx, app.Options{
		Settings: settings, Src: src, Model: model, DetectCfg: detectCfg,
		MaxWindows: 0, PollSleep: 5 * time.Millisecond, OnEvent: onEvent,
		EnableSpeechFsm: o.enableSpeechFsm, SpeechCfg: speechCfg,
		SegmentCfg:          func() segment.Config { c := segment.DefaultConfig(); c.OutputDir = o.segmentDir; return c }(),
		Notifier:            notifier,
		EnableAsr:           o.enableAsr,
		AsrModel:            asrModel,
		AsrConfig:           asrCfg,
		AsrPreprocessConfig: asrPrepCfg,
		OnAsrStatus:         onAsrStatus,
		OnSedScore:          onSedScore,
	})
	return res, nil
}

// webDeviceName은 모니터 머리글의 장치 이름이다(미지정이면 호스트 이름).
func webDeviceName(name string) string {
	if name != "" {
		return name
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "SIREN"
}

// webMeta는 머리글 둘째 줄이다. 데모(2026-10-26 월)용으로 켜진 기능 나열 없이 고정 문구만 보인다(사용자 요청).
func webMeta(o options) string {
	_ = o
	return "On-device 분석 · AcuSed"
}

// webURLs는 콘솔에 띄울 접속 주소다. ":8080"처럼 모든 인터페이스면 이 기기의 IPv4 주소마다 하나씩.
func webURLs(addr string) []string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return []string{"http://" + addr + "/"}
	}
	ip := net.ParseIP(host)
	if host != "" && (ip == nil || !ip.IsUnspecified()) {
		return []string{"http://" + net.JoinHostPort(host, port) + "/"}
	}
	var out []string
	if ifaces, err := net.InterfaceAddrs(); err == nil {
		for _, a := range ifaces {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
				out = append(out, "http://"+net.JoinHostPort(n.IP.String(), port)+"/")
			}
		}
	}
	return append(out, "http://"+net.JoinHostPort("127.0.0.1", port)+"/")
}

// exitCode는 Result를 프로세스 exit code로 매핑한다(GD-044): 치명 shutdown=1, 그 외=0.
func exitCode(res app.Result) int {
	if res.ShutdownTriggered {
		return 1
	}
	return 0
}

func main() {
	o, err := parseFlags(os.Args[1:])
	if err != nil {
		os.Exit(2)
	}

	// root context: OS 시그널이 곧 graceful shutdown 트리거(→ 전 스테이지 ctx 취소). 선택적 --timeout.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if o.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.timeout)
		defer cancel()
	}

	res, err := run(ctx, o)
	if err != nil {
		log.Printf("acu-sed: setup error: %v", err)
		os.Exit(2)
	}

	reason := "완료/시그널"
	if res.ShutdownTriggered {
		reason = "치명(Supervisor graceful shutdown)"
	}
	log.Printf("acu-sed done (%s): sed_score=%d class_event=%d severity_change=%d severity_status=%d yamnet_scores=%d segment_cmd=%d asr_result=%d final_severity=%s",
		reason, res.SedScores, res.ClassEvents, res.SeverityChanges, res.SeverityStatuses, res.YamnetScores, res.SegmentCmds, res.AsrResults, res.FinalSeverity)
	for name, d := range res.Drops {
		if d.DroppedNew > 0 || d.DroppedOld > 0 {
			log.Printf("  drop[%s]: new=%d old=%d", name, d.DroppedNew, d.DroppedOld)
		}
	}
	for _, ev := range res.SystemEvents {
		log.Printf("  system_event: kind=%s ts=%.3f detail=%v", ev.Kind, ev.StreamTs, ev.Detail)
	}
	os.Exit(exitCode(res))
}
