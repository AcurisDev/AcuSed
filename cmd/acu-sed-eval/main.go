// Command acu-sed-eval는 리플레이 기반 튜닝·회귀 하네스다(Review_Improve P1).
//
// 임계값 튜닝을 "마이크 재실행 반복"에서 "녹음 클립 + 기대치 선언 + 자동 평가"로 바꾼다.
// 동시에 **행동 회귀 스위트**가 된다 — 골든 parity는 "Python과 같은가"를 잠그지만
// "감지 품질이 나빠지지 않았는가"는 아무도 잠그지 않고 있었다.
//
// 이 도구는 **순수 오프라인 소비자**다: detect 코어·실시간 경로를 일절 수정하지 않고
// `app.Run`(GD-043 조립부)을 그대로 재사용한다.
//
//	acu-sed-eval evaluate     --manifest m.yaml [--backend onnx --model ... --class-map ...]
//	acu-sed-eval sweep        --manifest m.yaml --category human_speech --param onset_threshold --grid 0.3:0.7:0.1
//	acu-sed-eval distribution --manifest m.yaml [--top 40]
//
// 실제 점수가 나오려면 `-tags onnx`(CGO + ORT + 모델 파일)가 필요하다. tag 없이도
// **빌드·테스트되며**, 모델/클립이 없으면 명확한 메시지와 함께 skip한다(CI에서 red 금지).
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/milesgo/acused/internal/app"
	"github.com/milesgo/acused/internal/audio"
	"github.com/milesgo/acused/internal/config"
	"github.com/milesgo/acused/internal/detect"
	"github.com/milesgo/acused/internal/eval"
	"github.com/milesgo/acused/internal/sed"
	"github.com/milesgo/acused/internal/speech"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "evaluate":
		err = runEvaluate(os.Args[2:])
	case "sweep":
		err = runSweep(os.Args[2:])
	case "distribution":
		err = runDistribution(os.Args[2:])
	case "compare":
		err = runCompare(os.Args[2:])
	case "siren":
		err = runSiren(os.Args[2:])
	case "impulse":
		err = runImpulse(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "acu-sed-eval: 알 수 없는 모드 %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "acu-sed-eval: %v\n", err)
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `acu-sed-eval — 리플레이 기반 튜닝·회귀 하네스

모드:
  evaluate      매니페스트의 클립을 리플레이해 기대치와 대조 (PASS/FAIL 표, exit 1 = FAIL 있음)
  sweep         카테고리 파라미터를 그리드로 바꿔가며 evaluate 반복
  distribution  클래스별 raw 점수 분포(백분위) 수집 — 근거 있는 임계값 산출용
  siren         사이렌 검출기(음높이 궤적)를 WAV에 돌려 패턴별 발화율 측정 — 모델 불필요
  impulse       총성 순간음 검출기를 WAV에 돌려 순간음 목록·점수·창 발화율 측정 — 모델 불필요

각 모드의 플래그는 "acu-sed-eval <모드> -h"로 확인한다.
`)
}

// commonFlags는 세 모드가 공유하는 배선 플래그다.
type commonFlags struct {
	manifest    string
	config      string
	backend     string
	modelPath   string
	classMap    string
	screamHead  string
	numSamples  int
	forceBatch  bool
	aggregation string
	blockSize   int
	timeout     time.Duration
}

func (c *commonFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&c.manifest, "manifest", "", "클립 매니페스트 YAML 경로 (필수)")
	fs.StringVar(&c.config, "config", "", "event_detection.yaml 경로 (비우면 매니페스트의 config, 그것도 없으면 DefaultConfig)")
	fs.StringVar(&c.backend, "backend", "onnx", "SED 백엔드: dummy | onnx | logmel-onnx (onnx 계열은 -tags onnx 필요)")
	fs.StringVar(&c.modelPath, "model", "", "ONNX 모델 경로")
	fs.StringVar(&c.classMap, "class-map", "", "class map CSV 경로 (backend=onnx)")
	fs.StringVar(&c.screamHead, "scream-head", "", "scream 헤드 ONNX 경로 (backend=onnx; __scream_head__ 합성 스코어 주입, GD-076)")
	fs.IntVar(&c.numSamples, "expected-num-samples", 15360, "ONNX 고정 입력 길이 (backend=onnx)")
	fs.BoolVar(&c.forceBatch, "force-batch-dim", true, "ONNX 입력을 (1,N)으로 (backend=onnx)")
	fs.StringVar(&c.aggregation, "aggregation", "max", "ONNX 시간축 집계: max | mean")
	fs.IntVar(&c.blockSize, "block-size", 1024, "입력 블록 크기(프레임)")
	fs.DurationVar(&c.timeout, "clip-timeout", 60*time.Second, "클립 1개당 안전 타임아웃")
}

// setup은 매니페스트·config·모델을 준비한다.
func (c *commonFlags) setup() (eval.Manifest, detect.EventDetectionConfig, sed.Model, config.Settings, speech.Config, error) {
	var zero detect.EventDetectionConfig
	settings := config.Default()
	speechCfg := speech.DefaultConfig()
	if c.manifest == "" {
		return eval.Manifest{}, zero, nil, settings, speechCfg, fmt.Errorf("--manifest는 필수다")
	}
	mf, err := eval.LoadManifest(c.manifest)
	if err != nil {
		return eval.Manifest{}, zero, nil, settings, speechCfg, err
	}

	cfgPath := c.config
	if cfgPath == "" {
		cfgPath = mf.ConfigPath
	}
	cfg := detect.DefaultConfig()
	if cfgPath != "" {
		cfg, err = detect.LoadConfigFromYAML(cfgPath)
		if err != nil {
			return mf, zero, nil, settings, speechCfg, fmt.Errorf("config 로드(%s): %w", cfgPath, err)
		}
		// 같은 파일의 Go 확장 섹션 `speech_fsm:`도 읽는다(GD-071). 섹션이 없으면 기본값.
		speechCfg, err = speech.LoadFromYAML(cfgPath)
		if err != nil {
			return mf, zero, nil, settings, speechCfg, fmt.Errorf("speech config 로드(%s): %w", cfgPath, err)
		}
	}

	model, err := app.NewModel(app.ModelSpec{
		Backend:            c.backend,
		ModelPath:          c.modelPath,
		ClassMapPath:       c.classMap,
		ExpectedNumSamples: c.numSamples,
		ForceBatchDim:      c.forceBatch,
		Aggregation:        c.aggregation,
		HopSeconds:         settings.SedHopSeconds,
		SampleRateHz:       settings.AudioSampleRateHz,
		ScreamHeadPath:     c.screamHead,
	})
	if err != nil {
		return mf, zero, nil, settings, speechCfg, fmt.Errorf("백엔드(%s): %w", c.backend, err)
	}
	return mf, cfg, model, settings, speechCfg, nil
}

// replayClip은 클립 하나를 리플레이해 관측을 반환한다.
//
// 두 함정을 여기서 방어한다(둘 다 **조용히** 잘못되는 종류다):
//   - MaxWindows를 클립 길이에서 정확히 계산한다. 크게 잡으면 오지 않을 윈도우를 기다리며 멈추고,
//     0(무제한)이면 아예 끝나지 않는다.
//   - RingBufferSeconds를 클립 길이 이상으로 잡는다. FileSource는 realtime 페이싱 없이 즉시
//     전량 전달하므로, 링이 짧으면 overwrite되어 SED가 뒤처지고 윈도우가 **에러 없이** 스킵된다.
func replayClip(ctx context.Context, wavPath string, cfg detect.EventDetectionConfig,
	model sed.Model, settings config.Settings, blockSize int, timeout time.Duration,
	speechCfg speech.Config, enableSpeechFsm bool) (eval.Observed, error) {

	src, err := audio.NewFileSourceFromWAV(wavPath, settings.AudioSampleRateHz, blockSize)
	if err != nil {
		return eval.Observed{}, err
	}
	dur := src.DurationSeconds()
	windows := eval.PlanWindows(dur, settings.SedWindowSeconds, settings.SedHopSeconds)
	if windows <= 0 {
		return eval.Observed{}, fmt.Errorf("클립이 너무 짧다(%.2fs < 윈도우 %.2fs)", dur, settings.SedWindowSeconds)
	}
	settings.RingBufferSeconds = eval.PlanRingSeconds(dur, settings.RingBufferSeconds)

	rec := eval.NewRecorder(wavPath, dur)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	res := app.Run(cctx, app.Options{
		Settings:        settings,
		Src:             src,
		Model:           model,
		DetectCfg:       cfg,
		MaxWindows:      windows,
		OnEvent:         rec.OnEvent,
		EnableSpeechFsm: enableSpeechFsm,
		SpeechCfg:       speechCfg,
		// SegmentCfg는 기본(pid 기반 임시 dir) — 평가는 세그먼트 **개수**만 보고
		// 파일 내용은 보지 않는다. Notifier도 기본 CollectorNotifier.
	})
	obs := rec.Finish(res.SedScores, res.SegmentCmds)
	// 처리 프레임이 계획보다 적으면 타임아웃/드롭이 있었다는 뜻 — 조용히 넘기지 않는다.
	if res.SedScores < windows {
		return obs, fmt.Errorf("처리 프레임 %d < 계획 %d (타임아웃 또는 드롭 의심)", res.SedScores, windows)
	}
	return obs, nil
}

// evaluateAll은 매니페스트 전체를 평가한다.
func evaluateAll(ctx context.Context, mf eval.Manifest, cfg detect.EventDetectionConfig,
	model sed.Model, settings config.Settings, blockSize int, timeout time.Duration,
	speechCfg speech.Config) eval.Report {

	var rep eval.Report
	for _, clip := range mf.Clips {
		r := eval.ClipResult{Clip: clip}
		if _, err := os.Stat(clip.Wav); err != nil {
			// 클립이 없으면 FAIL이 아니라 SKIP. 시드 클립(sample_sound)은 리포에 커밋돼
			// 있지만, 합성 발화 클립은 로컬 생성물이다(tools/eval/gen_speech_clips.py).
			r.Skipped = true
			r.SkipReason = fmt.Sprintf("클립 없음: %s", clip.Wav)
			rep.Results = append(rep.Results, r)
			continue
		}
		obs, err := replayClip(ctx, clip.Wav, cfg, model, settings, blockSize, timeout,
			speechCfg, clip.EnableSpeechFsm)
		if err != nil {
			r.Err = err
			rep.Results = append(rep.Results, r)
			continue
		}
		r.Observed = obs
		r.Failures = eval.Judge(clip.Expect, obs)
		rep.Results = append(rep.Results, r)
	}
	return rep
}

// ---- 모드 1: evaluate ----

func runEvaluate(args []string) error {
	fs := flag.NewFlagSet("evaluate", flag.ExitOnError)
	var c commonFlags
	c.register(fs)
	baseline := fs.String("write-baseline", "", "실측 결과를 기준선 매니페스트 YAML로 쓴다(기대치를 추측으로 박지 않기 위한 경로)")
	jsonOut := fs.String("json", "", "관측 결과를 JSON으로 덤프(궤적 포함)")
	showCoactive := fs.Bool("coactivity", false, "동시 점화 표 출력(Review §P5 판단 근거)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	mf, cfg, model, settings, speechCfg, err := c.setup()
	if err != nil {
		return err
	}

	rep := evaluateAll(context.Background(), mf, cfg, model, settings, c.blockSize, c.timeout, speechCfg)
	fmt.Print(rep.Format())
	if *showCoactive {
		fmt.Print(eval.FormatCoactivity(rep.Results))
	}

	if *baseline != "" {
		if err := writeBaseline(*baseline, mf, rep); err != nil {
			return err
		}
		fmt.Printf("\n기준선 매니페스트 → %s\n", *baseline)
	}
	if *jsonOut != "" {
		if err := writeJSON(*jsonOut, rep); err != nil {
			return err
		}
		fmt.Printf("관측 JSON → %s\n", *jsonOut)
	}

	_, fail, _ := rep.Summary()
	if fail > 0 {
		os.Exit(1) // CI 게이트
	}
	return nil
}

// writeBaseline은 **실측 결과를** 기대치로 하는 매니페스트를 쓴다.
//
// 추측으로 기대치를 박아넣으면 FAIL이 났을 때 "엔진이 틀린 건지 기대치가 틀린 건지"를
// 구분할 수 없다. 먼저 재고, 그 실측을 회귀 기준선으로 고정한다.
func writeBaseline(path string, mf eval.Manifest, rep eval.Report) error {
	out := eval.Manifest{ConfigPath: mf.ConfigPath}
	for _, r := range rep.Results {
		if r.Skipped || r.Err != nil {
			out.Clips = append(out.Clips, r.Clip) // 원본 유지
			continue
		}
		ce := r.Observed.ClassEvents
		clip := eval.Clip{
			Wav:             r.Clip.Wav,
			Note:            r.Clip.Note,
			EnableSpeechFsm: r.Clip.EnableSpeechFsm,
			Expect: eval.Expect{
				FinalSeverity:         r.Observed.FinalSeverity,
				MaxSeverity:           r.Observed.MaxSeverity,
				MustIncludeCategories: r.Observed.Categories,
				MinClassEvents:        &ce,
			},
		}
		// 세그먼트 수는 Speech FSM을 켠 클립에서만 의미가 있다. 정확값으로 고정한다
		// (min만 두면 세그먼트가 늘어나는 회귀 — 과분절 — 를 놓친다).
		if r.Clip.EnableSpeechFsm {
			sc := r.Observed.SegmentCmds
			clip.Expect.MinSegmentCmds = &sc
			clip.Expect.MaxSegmentCmds = &sc
		}
		out.Clips = append(out.Clips, clip)
	}
	raw, err := eval.WriteManifest(out)
	if err != nil {
		return err
	}
	header := []byte("# 자동 생성 기준선(acu-sed-eval evaluate --write-baseline).\n" +
		"# 도메인 기대치가 아니라 **현재 동작의 실측**이다 — 회귀 고정용.\n" +
		"# 실측이 도메인 기대와 어긋나는 항목은 note에 TODO(tuning):으로 남긴다.\n")
	return os.WriteFile(path, append(header, raw...), 0o644)
}

func writeJSON(path string, rep eval.Report) error {
	type clipJSON struct {
		Wav      string        `json:"wav"`
		Passed   bool          `json:"passed"`
		Skipped  bool          `json:"skipped,omitempty"`
		Failures []string      `json:"failures,omitempty"`
		Observed eval.Observed `json:"observed"`
	}
	var out []clipJSON
	for _, r := range rep.Results {
		out = append(out, clipJSON{
			Wav: r.Clip.Wav, Passed: r.Passed(), Skipped: r.Skipped,
			Failures: r.Failures, Observed: r.Observed,
		})
	}
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// ---- 모드 2: sweep ----

func runSweep(args []string) error {
	fs := flag.NewFlagSet("sweep", flag.ExitOnError)
	var c commonFlags
	c.register(fs)
	category := fs.String("category", "", "스윕할 카테고리 이름 (필수)")
	param := fs.String("param", "onset_threshold", "onset_threshold | active_threshold | severity_weight")
	grid := fs.String("grid", "", "값 목록 \"0.3,0.5\" 또는 범위 \"0.3:0.7:0.1\" (필수)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *category == "" || *grid == "" {
		return fmt.Errorf("--category와 --grid는 필수다")
	}
	p, err := eval.ParseSweepParam(*param)
	if err != nil {
		return err
	}
	values, err := eval.ParseGrid(*grid)
	if err != nil {
		return err
	}
	mf, cfg, model, settings, speechCfg, err := c.setup()
	if err != nil {
		return err
	}

	var cells []eval.SweepCell
	for _, v := range values {
		// **메모리에서만** 패치한다 — 운영 YAML을 스윕이 덮어쓰면 중단 시 설정이 오염된다.
		patched, err := eval.PatchCategory(cfg, *category, p, v)
		if err != nil {
			return err
		}
		rep := evaluateAll(context.Background(), mf, patched, model, settings, c.blockSize, c.timeout, speechCfg)
		pass, fail, _ := rep.Summary()
		cell := eval.SweepCell{Value: v, Passed: pass, Total: pass + fail}
		for _, r := range rep.Results {
			if r.Skipped || r.Err != nil {
				continue
			}
			cell.Detail = append(cell.Detail, fmt.Sprintf("%s:%s/agg=%.2f",
				filepath.Base(r.Clip.Wav), r.Observed.MaxSeverity, r.Observed.MaxAggregate))
		}
		cells = append(cells, cell)
		fmt.Printf("  %s=%.4g → PASS %d/%d\n", p, v, cell.Passed, cell.Total)
	}
	fmt.Print(eval.FormatSweepTable(*category, p, cells))
	return nil
}

// ---- 모드 3: distribution ----

func runDistribution(args []string) error {
	fs := flag.NewFlagSet("distribution", flag.ExitOnError)
	var c commonFlags
	c.register(fs)
	top := fs.Int("top", 40, "출력할 상위 클래스 수(최대 점수 기준). 0이면 전부")
	threshold := fs.Float64("threshold", 0.3, "over_threshold_frac 계산 기준값")
	csvOut := fs.String("csv", "", "전체 통계를 CSV로 덤프(클래스 전수)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	mf, cfg, model, settings, speechCfg, err := c.setup()
	if err != nil {
		return err
	}

	// 모델을 감싸 **전체 class_scores**를 관측한다. yamnet_scores 이벤트는 상위 8개뿐이라
	// 저점수 클래스(P6가 문제 삼는 대상)의 통계가 통째로 사라진다.
	col := eval.NewScoreCollector()
	// 레벨(rms_dbfs)도 같은 데코레이터에서 관측한다 — detect의 level_gate와 대조하려면 필요한데,
	// rms_dbfs는 sed_score에만 있고 OnEvent로는 흐르지 않는다(017/GD-073).
	lv := &eval.LevelCollector{}
	recording := eval.RecordingModel{Inner: model, Collector: col, Levels: lv}

	clips := 0
	for _, clip := range mf.Clips {
		if _, err := os.Stat(clip.Wav); err != nil {
			fmt.Printf("SKIP %s (클립 없음)\n", clip.Wav)
			continue
		}
		if _, err := replayClip(context.Background(), clip.Wav, cfg, recording, settings, c.blockSize, c.timeout,
			speechCfg, clip.EnableSpeechFsm); err != nil {
			fmt.Printf("ERROR %s: %v\n", clip.Wav, err)
			continue
		}
		clips++
	}
	if clips == 0 {
		return fmt.Errorf("평가한 클립이 없다(클립 파일을 확인하라)")
	}

	// 레벨 요약 — detect level_gate(min_rms_db_for_onset 등)와 대조용.
	p05, p50l, p95l, maxl := lv.Stats()
	fmt.Printf("\n입력 레벨 rms_dbfs — p05 %.1f · p50 %.1f · p95 %.1f · max %.1f (윈도우 %d개)\n",
		p05, p50l, p95l, maxl, lv.Frames())
	fmt.Printf("  참고: level_gate.min_rms_db_for_onset=%.1f · weight ramp %.1f~%.1f\n",
		cfg.LevelGate.MinRmsDbForOnset, cfg.LevelGate.WeightLminDb, cfg.LevelGate.WeightLmaxDb)

	stats := col.Stats(*threshold)
	fmt.Printf("\n클래스별 raw 점수 분포 — 클립 %d개 · 윈도우 %d개 · 클래스 %d종\n",
		clips, col.Frames(), len(stats))
	fmt.Printf("%-38s %7s %7s %7s %7s %7s  %s\n", "클래스", "p50", "p90", "p95", "p99", "max", ">임계 비율")
	fmt.Println(repeat("-", 100))
	shown := stats
	if *top > 0 && len(stats) > *top {
		shown = stats[:*top]
	}
	for _, s := range shown {
		fmt.Printf("%-38s %7.4f %7.4f %7.4f %7.4f %7.4f  %6.2f%%\n",
			truncate(s.Label, 38), s.P50, s.P90, s.P95, s.P99, s.Max, s.OverThresholdFrac*100)
	}
	if *top > 0 && len(stats) > *top {
		fmt.Printf("... (%d개 더, 전수는 --csv)\n", len(stats)-*top)
	}

	if *csvOut != "" {
		if err := writeStatsCSV(*csvOut, stats); err != nil {
			return err
		}
		fmt.Printf("\n전체 통계 CSV → %s\n", *csvOut)
	}
	return nil
}

func writeStatsCSV(path string, stats []eval.ClassStats) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()
	if err := w.Write([]string{"label", "count", "min", "mean", "p50", "p90", "p95", "p99", "max", "over_threshold_frac"}); err != nil {
		return err
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].Max > stats[j].Max })
	for _, s := range stats {
		rec := []string{
			s.Label, strconv.Itoa(s.Count),
			ftoa(s.Min), ftoa(s.Mean), ftoa(s.P50), ftoa(s.P90),
			ftoa(s.P95), ftoa(s.P99), ftoa(s.Max), ftoa(s.OverThresholdFrac),
		}
		if err := w.Write(rec); err != nil {
			return err
		}
	}
	return nil
}

func ftoa(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func repeat(s string, n int) string {
	out := make([]byte, 0, len(s)*n)
	for i := 0; i < n; i++ {
		out = append(out, s...)
	}
	return string(out)
}
