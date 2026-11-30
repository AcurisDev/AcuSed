package platform

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/backend/onnx"
	"github.com/acurisdev/acused/internal/asr"
	"github.com/acurisdev/acused/internal/sed"
	"github.com/acurisdev/acused/sink"
	"github.com/acurisdev/acused/sink/web"
	"github.com/acurisdev/acused/sink/zmq"
	"github.com/acurisdev/acused/source"
)

// SourceFactory는 플랫폼이 허용하는 입력을 설정에서 만든다. 지원하지 않는 audio.source면 오류.
type SourceFactory func(c Config) (acused.Source, error)

// Exit code(GD-044): 정상·시그널 종료 0, 엔진 치명 종료 1, 설정·준비 오류 2.
const (
	ExitOK    = 0
	ExitFatal = 1
	ExitSetup = 2
)

// Main은 플랫폼 main의 본체다: 플래그 → 설정 → 엔진 실행 → 종료 코드. os.Exit는 여기서 한 번.
func Main(platform string, newSource SourceFactory) {
	os.Exit(Run(os.Args[1:], platform, newSource))
}

// Run은 Main의 테스트 가능한 형태다(종료 코드를 돌려준다).
func Run(args []string, platform string, newSource SourceFactory) int {
	fs := flag.NewFlagSet("acused", flag.ContinueOnError)
	cfgPath := fs.String("config", "config.yaml", "플랫폼 설정 파일")
	wav := fs.String("wav", "", "시험: 이 WAV로 입력을 바꾼다(audio.source=file)")
	src := fs.String("source", "", "시험: audio.source 덮어쓰기(device | file | ipnc | compass)")
	webAddr := fs.String("web", "", "시험: output.web.addr 덮어쓰기(예: :8080)")
	name := fs.String("name", "", "output.web.name 덮어쓰기(모니터 머리글 장치 이름)")
	jsonl := fs.String("jsonl", "", "output.jsonl 덮어쓰기(모든 메시지를 JSONL로)")
	dump := fs.String("dump", "", "audio.dump 덮어쓰기(엔진이 받은 16k mono를 WAV로)")
	ring := fs.Float64("ring-buffer-seconds", 0, "engine.ring_buffer_seconds 덮어쓰기(파일 입력은 파일 길이 이상)")
	verbose := fs.Bool("log-verbose", false, "프레임마다 상태까지 콘솔에(시끄러움)")
	timeout := fs.Duration("timeout", 0, "이 시간이 지나면 끝낸다(0 = 시그널·치명 오류까지)")
	printCfg := fs.Bool("print-config", false, "최종 적용 설정을 출력하고 끝낸다")
	if err := fs.Parse(args); err != nil {
		return ExitSetup
	}

	c, err := Load(*cfgPath)
	if err != nil {
		log.Printf("acused: %v", err)
		return ExitSetup
	}
	if c.Platform == "" {
		c.Platform = platform
	}
	if *wav != "" {
		abs, _ := filepath.Abs(*wav) // 플래그 경로는 현재 디렉터리 기준
		c.Audio.Source, c.Audio.File.Path = "file", abs
	}
	if *src != "" {
		c.Audio.Source = *src
	}
	if *webAddr != "" {
		c.Output.Web.Addr = *webAddr
	}
	if *name != "" {
		c.Output.Web.Name = *name
	}
	if *jsonl != "" {
		c.Output.JSONL, _ = filepath.Abs(*jsonl)
	}
	if *dump != "" {
		c.Audio.Dump, _ = filepath.Abs(*dump)
	}
	if *ring > 0 {
		c.Engine.RingBufferSeconds = *ring
	}
	if *verbose {
		c.Output.LogEvents, c.Output.LogVerbose = true, true
	}
	if err := c.validate(); err != nil {
		log.Printf("acused: %v", err)
		return ExitSetup
	}
	if *printCfg {
		fmt.Print(c.YAML())
		return ExitOK
	}

	if c.Output.LogFile != "" {
		if c.Output.LogMaxMB <= 0 {
			c.Output.LogMaxMB = 5
		}
		lf, err := openRotating(c.Path(c.Output.LogFile), int64(c.Output.LogMaxMB)<<20)
		if err != nil {
			log.Printf("acused: %v", err)
			return ExitSetup
		}
		defer lf.Close()
		log.SetOutput(lf)
		defer log.SetOutput(os.Stderr)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *timeout)
		defer cancel()
	}
	res, err := run(ctx, c, newSource)
	if err != nil {
		log.Printf("acused: 준비 실패: %v", err)
		return ExitSetup
	}
	logResult(res)
	if res.ShutdownTriggered {
		return ExitFatal
	}
	return ExitOK
}

// run은 설정대로 엔진을 조립해 돌린다. 닫는 순서: 출력·입력 → 모델 → ORT 환경(defer LIFO).
func run(ctx context.Context, c Config, newSource SourceFactory) (acused.Result, error) {
	rules, err := acused.LoadRules(c.Path(c.Rules))
	if err != nil {
		return acused.Result{}, err
	}

	// ORT 환경 정리는 모든 모델을 닫은 **뒤**(GD-074) — 가장 먼저 걸어 가장 나중에 돈다.
	defer func() {
		if err := onnx.Shutdown(); err != nil {
			log.Printf("acused: onnx shutdown: %v", err)
		}
	}()
	model, err := newModel(c)
	if err != nil {
		return acused.Result{}, err
	}
	defer closeIf(model, "model")

	var asrModel acused.AsrModel
	if c.ASR.Enabled && c.ASR.Backend == "onnx" {
		if asrModel, err = onnx.NewASR(onnx.ASRConfig{
			ModelPath: c.Path(c.ASR.Model), LabelsPath: c.Path(c.ASR.Labels), LibraryPath: c.Path(c.Backend.OrtLibrary),
		}); err != nil {
			return acused.Result{}, err
		}
		defer closeIf(asrModel, "asr model")
	} else if c.ASR.Enabled {
		asrModel = asr.DummyAsrModel{}
	}

	in, err := newSource(c)
	if err != nil {
		return acused.Result{}, err
	}
	rawIn := in // 원음 듣기는 감싸기(dump) 전 입력에 붙인다
	if c.Audio.Dump != "" {
		var closer io.Closer
		if in, closer, err = source.WithDump(in, c.Path(c.Audio.Dump)); err != nil {
			return acused.Result{}, fmt.Errorf("audio.dump: %w", err)
		}
		defer closeIf(closer, "audio dump")
	}

	var notifier acused.Notifier
	if c.Output.ZMQ.Endpoint != "" {
		if notifier, err = zmq.NewNotifier(ctx, c.Output.ZMQ.Endpoint, c.Output.ZMQ.Bind); err != nil {
			return acused.Result{}, err
		}
		defer closeIf(notifier, "zmq")
	}

	var outs []func(acused.Message)
	if c.Output.JSONL != "" {
		f, closer, err := sink.JSONL(c.Path(c.Output.JSONL))
		if err != nil {
			return acused.Result{}, err
		}
		defer closeIf(closer, "jsonl")
		outs = append(outs, f)
	}
	if c.Output.LogEvents {
		outs = append(outs, sink.Console(c.Output.LogVerbose))
	}
	segDir := c.Path(c.Speech.SegmentDir)
	var mon *web.Monitor
	if c.Output.Web.Addr != "" {
		if c.Output.Web.Audio && segDir == "" {
			// 엔진 기본 세그먼트 경로와 같게 맞춰 서버가 같은 디렉터리를 읽게 한다.
			segDir = filepath.Join(os.TempDir(), fmt.Sprintf("acu_segments_%d", os.Getpid()))
		}
		if mon, err = web.Start(ctx, web.Config{Addr: c.Output.Web.Addr, Name: c.Output.Web.Name, ServeAudio: c.Output.Web.Audio,
			SegmentDir: segDir, LiveAudio: c.Output.Web.LiveAudio}); err != nil {
			return acused.Result{}, err
		}
		if c.Output.Web.LiveAudio {
			if t, ok := rawIn.(acused.RawTapper); ok {
				t.SetRawTap(mon.OnRawAudio)
				log.Printf("acused: web: 원음 듣기 켜짐(/audio) — 입력 %s를 받은 그대로 보낸다", c.Audio.Source)
			} else {
				log.Printf("acused: web: 원음 듣기는 입력 %s에서 지원하지 않는다(compass만)", c.Audio.Source)
			}
		}
		defer closeIf(mon, "web")
		for _, u := range mon.URLs() {
			log.Printf("acused: web monitor %s", u)
		}
		outs = append(outs, mon.OnEvent)
		notifier = mon.WrapNotifier(notifier)
	}

	o := acused.Options{
		Rules: rules,
		Features: acused.Features{
			Normalize: c.Features.Normalize, SirenDSP: c.Features.SirenDSP, GunImpulse: c.Features.GunImpulse,
			Composite: c.Features.Composite, SpeechSegments: c.Speech.Enabled, ASR: c.ASR.Enabled,
		},
		Source: in, Model: model, AsrModel: asrModel, Notifier: notifier,
		RingBufferSeconds: c.Engine.RingBufferSeconds, SegmentDir: segDir,
		OnEvent: sink.Fanout(outs...),
	}
	console := c.Output.LogEvents
	if c.ASR.Enabled && (console || mon != nil) {
		o.OnAsrStatus = func(state string, segStart, segLatest float64) {
			if console {
				log.Printf("asr[%s] seg=[%.2f,%.2f]", state, segStart, segLatest)
			}
			if mon != nil {
				mon.OnAsrStatus(state, segStart, segLatest)
			}
		}
	}
	if mon != nil {
		o.OnSedScore = mon.OnSedScore
	}

	log.Printf("acused[%s]: 시작 — 입력 %s · 백엔드 %s · 정규화 %v · 사이렌 %v · 순간음 %v · 복합 %v · 발화 %v · ASR %v (SIGINT/SIGTERM으로 종료)",
		c.Platform, describeSource(c), c.Backend.Type, c.Features.Normalize, c.Features.SirenDSP, c.Features.GunImpulse,
		c.Features.Composite, c.Speech.Enabled, c.ASR.Enabled)
	return acused.Run(ctx, o)
}

func newModel(c Config) (acused.Model, error) {
	if c.Backend.Type == "dummy" {
		return sed.DummyModel{ClassName: "sed_dummy"}, nil
	}
	return onnx.NewSED(onnx.SEDConfig{
		Kind: c.Backend.Kind, ModelPath: c.Path(c.Backend.Model), ClassMapPath: c.Path(c.Backend.ClassMap),
		ScreamHeadPath: c.Path(c.Backend.ScreamHead), ExpectedNumSamples: c.Backend.ExpectedNumSamples,
		ForceBatchDim: c.Backend.ForceBatchDim, Aggregation: c.Backend.Aggregation, LibraryPath: c.Path(c.Backend.OrtLibrary),
	})
}

func describeSource(c Config) string {
	switch c.Audio.Source {
	case "file":
		return "file " + c.Path(c.Audio.File.Path)
	case "ipnc":
		return "ipnc " + c.Audio.Ipnc.Addr + " " + gainDesc(c.Audio)
	case "compass":
		k := c.Audio.Compass
		return fmt.Sprintf("compass_audio %dHz mono=%s queue=%d %s", k.Rate, k.Mono, k.Queue, gainDesc(c.Audio))
	default:
		d := c.Audio.Device
		return fmt.Sprintf("device %q %s %dHz %dch %s", d.Name, d.Backend, d.Rate, d.Channels, gainDesc(c.Audio))
	}
}

// gainDesc는 게인 단계(GD-102)를 한 줄로 적는다: "gain 10.00 hp 80Hz limiter".
func gainDesc(a AudioConfig) string {
	s := fmt.Sprintf("gain %.2f", a.Gain)
	if a.HighpassHz > 0 {
		s += fmt.Sprintf(" hp %gHz", a.HighpassHz)
	}
	if a.Limiter {
		s += " limiter"
	}
	return s
}

func closeIf(v any, what string) {
	if cl, ok := v.(io.Closer); ok && cl != nil {
		if err := cl.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			log.Printf("acused: %s close: %v", what, err)
		}
	}
}

func logResult(res acused.Result) {
	reason := "완료/시그널"
	if res.ShutdownTriggered {
		reason = "치명(엔진이 스스로 멈춤)"
	}
	log.Printf("acused done (%s): sed_score=%d class_event=%d severity_change=%d severity_status=%d yamnet_scores=%d segment_cmd=%d asr_result=%d final_severity=%s",
		reason, res.SedScores, res.ClassEvents, res.SeverityChanges, res.SeverityStatuses, res.YamnetScores, res.SegmentCmds, res.AsrResults, res.FinalSeverity)
	for name, d := range res.Drops {
		if d.DroppedNew > 0 || d.DroppedOld > 0 {
			log.Printf("  drop[%s]: new=%d old=%d", name, d.DroppedNew, d.DroppedOld)
		}
	}
	for _, ev := range res.SystemEvents {
		log.Printf("  system_event: kind=%s ts=%.3f detail=%v", ev.Kind, ev.StreamTs, ev.Detail)
	}
}

// NoSource는 플랫폼이 지원하지 않는 입력에 쓰는 오류다.
func NoSource(platform, src string) error {
	return fmt.Errorf("%s: audio.source %q는 이 플랫폼에서 지원하지 않는다", platform, src)
}
