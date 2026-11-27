//go:build onnx

package main

// compare 서브커맨드(-tags onnx): YAMNet 단독 vs 전이학습 헤드를 **프레임 레벨**로 비교한다(GD-078).
// distribution을 템플릿으로 — 모델 데코레이터(eval.FrameRecorder)로 프레임별 관측을 손실 없이 모은다.
// detect 코어·파이프라인 불변(오프라인 소비자). 멀티라벨 헤드는 **eval 전용** — app/cmd 런타임 미배선.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/acurisdev/acused/internal/app"
	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/config"
	"github.com/acurisdev/acused/internal/detect"
	"github.com/acurisdev/acused/internal/eval"
	"github.com/acurisdev/acused/internal/rules"
	"github.com/acurisdev/acused/internal/sed"
	"github.com/acurisdev/acused/internal/sed/onnx"
)

func runCompare(args []string) error {
	fs := flag.NewFlagSet("compare", flag.ExitOnError)
	manifest := fs.String("manifest", "", "클립 매니페스트 YAML (positive/negative는 must_include/must_not_trigger로 판정)")
	cfgPath := fs.String("config", "", "판정 규칙(configs/engine 또는 한 파일) — positive 카테고리의 YAMNet 라벨 목록에 필요")
	modelPath := fs.String("model", "", "YAMNet ONNX 경로 (필수)")
	classMap := fs.String("class-map", "", "class map CSV")
	headPath := fs.String("head", "", "전이학습 헤드 ONNX 경로 (필수)")
	headKind := fs.String("head-kind", "multilabel", "binary | multilabel")
	headClasses := fs.String("head-classes", "scream,pain,crying,gasp,cough_sneeze,laughter", "멀티라벨 클래스 순서(콤마)")
	posCat := fs.String("positive-categories", "human_scream_shout", "positive/negative 판정 기준 카테고리")
	yThr := fs.Float64("y-thr", 0.5, "혼동표용 YAMNet 임계")
	hThr := fs.Float64("h-thr", 0.5, "혼동표용 헤드-scream 임계")
	alpha := fs.Float64("alpha", 0.5, "weighted 결합의 α (α·y+(1-α)·h)")
	swLo := fs.Float64("sweep-lo", 0.1, "스윕 하한")
	swHi := fs.Float64("sweep-hi", 0.95, "스윕 상한")
	swN := fs.Int("sweep-n", 18, "스윕 점 수")
	collectNeg := fs.String("collect-negatives", "", "이 디렉터리의 wav를 negative로 추가 수집(YAMNet 오점화 프레임 관측)")
	timeline := fs.Bool("timeline", false, "프레임 타임라인 출력(022 관측성)")
	timelineMode := fs.String("timeline-mode", "augment", "타임라인 flag 판정 결합 방식")
	timelineThr := fs.Float64("timeline-thr", -1, "타임라인 결합점수 임계(음수면 --h-thr 사용)")
	timelineOnlyFlagged := fs.Bool("timeline-only-flagged", false, "플래그(FA/MISS/RECOVER) 있는 행만")
	timelineMaxRows := fs.Int("timeline-max-rows", 40, "클립당 최대 행(0=전부)")
	showTop := fs.Int("show-top", 0, "YAMNet 상위 K 클래스 동반 출력(0=off)")
	levelGate := fs.Float64("level-gate", 0, "레벨 게이트 dB 적용 결과 추가 출력(0=off, 예: -55). detect min_rms_db_for_onset의 프레임 근사(023)")
	gateSweep := fs.Bool("gate-sweep", false, "게이트 dB 스윕 표(-70~-40)")
	yamnetThr := fs.Float64("yamnet-thr", 0.15, "and_gate의 YAMNet-scream 최소 임계(025)")
	andHeadThr := fs.Float64("and-head-thr", 0.824, "and_gate/클립표의 head 임계(기본 019 onset 0.824)")
	yamnetSweep := fs.Bool("yamnet-sweep", false, "and_gate YAMNet 임계 스윕 표(0.02~0.40) + 안전 마진(025)")
	outPath := fs.String("out", "", "FrameObs 원본 + 요약을 JSON으로 덤프")
	blockSize := fs.Int("block-size", 1024, "입력 블록 크기")
	timeout := fs.Duration("clip-timeout", 120*time.Second, "클립당 타임아웃")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *manifest == "" || *modelPath == "" || *headPath == "" {
		return fmt.Errorf("--manifest, --model, --head는 필수다")
	}

	settings := config.Default()
	mf, err := eval.LoadManifest(*manifest)
	if err != nil {
		return err
	}
	cp := *cfgPath
	if cp == "" {
		cp = mf.ConfigPath
	}
	rs, err := rules.Load(cp) // configs/engine 디렉터리 또는 한 파일(GD-097)
	if err != nil {
		return fmt.Errorf("config 로드(%s): %w", cp, err)
	}
	cfg := rs.Detect

	// positive 카테고리의 **YAMNet 라벨**(합성 __ 제외) — YAMNet 단독 기준선 계산용.
	yamLabels := yamnetLabelsForCategory(cfg, *posCat)
	if len(yamLabels) == 0 {
		return fmt.Errorf("config에서 카테고리 %q의 YAMNet 라벨을 찾지 못했다", *posCat)
	}

	var classes []string
	if *headKind == "multilabel" {
		for _, c := range strings.Split(*headClasses, ",") {
			if c = strings.TrimSpace(c); c != "" {
				classes = append(classes, c)
			}
		}
	}

	model, err := onnx.New(onnx.OnnxYamnetConfig{
		ModelPath:            *modelPath,
		ClassMapPath:         *classMap,
		Providers:            []string{"CPUExecutionProvider"},
		ExpectedSampleRateHz: settings.AudioSampleRateHz,
		ExpectedNumSamples:   15360,
		ForceBatchDim:        true,
		Aggregation:          "max",
		ScreamHeadPath:       *headPath,
		ExpectedModelSha256:  onnx.ExpectedYamnetSha256, // GD-076 feature-parity 가드 유지
		EmbeddingDim:         1024,
		HeadClasses:          classes, // 비면 binary
	})
	if err != nil {
		return fmt.Errorf("모델 구성: %w", err)
	}
	defer model.Close()

	var allObs []eval.FrameObs
	rec := &eval.FrameRecorder{Inner: model, YamnetLabels: yamLabels, HopSeconds: settings.SedHopSeconds,
		TopK: *showTop, Obs: &allObs}

	// 1) 매니페스트 클립.
	skipped := 0
	for _, clip := range mf.Clips {
		truth := eval.ClipTruth(clip.Expect, *posCat)
		if truth == "" {
			skipped++
			continue
		}
		if _, err := os.Stat(clip.Wav); err != nil {
			fmt.Printf("SKIP %s (클립 없음)\n", filepath.Base(clip.Wav))
			continue
		}
		if err := replayFrames(rec, clip.Wav, truth, cfg, settings, *blockSize, *timeout); err != nil {
			fmt.Printf("ERROR %s: %v\n", filepath.Base(clip.Wav), err)
		}
	}

	// 2) 네거티브 자동 수집(선택).
	if *collectNeg != "" {
		wavs, _ := filepath.Glob(filepath.Join(*collectNeg, "*.wav"))
		fmt.Printf("네거티브 수집: %s (%d wav)\n", *collectNeg, len(wavs))
		for _, w := range wavs {
			if err := replayFrames(rec, w, eval.TruthNegative, cfg, settings, *blockSize, *timeout); err != nil {
				fmt.Printf("  ERROR %s: %v\n", filepath.Base(w), err)
			}
		}
	}

	if len(allObs) == 0 {
		return fmt.Errorf("관측 프레임이 0이다 (클립 없음/전부 skip). 매니페스트/positive-categories 확인")
	}

	// ---- 리포트 ----
	fmt.Printf("\n관측 프레임: %d (positive/negative 판정된 클립만; skip %d)\n", len(allObs), skipped)
	fmt.Print(eval.FormatClipMax(eval.SummarizeByClip(allObs)))
	fmt.Print("\n")
	fmt.Print(eval.FormatConfusion(eval.BuildConfusion(allObs, *yThr, *hThr), *yThr, *hThr))
	fmt.Print(eval.FormatCombineTable(allObs, *hThr, *alpha))
	thrs := eval.LinThresholds(*swLo, *swHi, *swN)
	for _, mode := range eval.AllCombineModes {
		fmt.Print(eval.FormatSweep(allObs, mode, *alpha, thrs))
	}

	// 결합 방식 × hold 클립 단위 검출/오탐 + and_gate(025). 프레임 proxy와 별개 관점.
	cp2 := eval.CombineParams{Alpha: *alpha, HeadThr: *andHeadThr, YamnetThr: *yamnetThr}
	fmt.Print(eval.FormatCombineHoldTable(allObs, cp2, []int{1, 2, 3}))
	fmt.Print(eval.FormatSafetyMargin(allObs, *andHeadThr))
	if *yamnetSweep {
		yths := eval.LinThresholds(0.02, 0.40, 20)
		fmt.Print(eval.FormatYamnetSweep(allObs, *andHeadThr, 1, yths))
	}

	// 레벨 게이트 관측(023, 기본 off). detect 값 불변 — compare에서 측정만.
	if *levelGate < 0 {
		fmt.Print(eval.FormatGateComparison(allObs, *hThr, *alpha, *levelGate))
	}
	if *gateSweep {
		dbs := []float64{-70, -65, -60, -55, -50, -45, -40}
		fmt.Print(eval.FormatGateSweep(allObs, eval.CombineAugment, *hThr, *alpha, dbs))
	}

	// 프레임 타임라인(022, 기본 off). 산식 불변 — 이미 있는 데이터를 더 보여줄 뿐.
	if *timeline {
		tThr := *timelineThr
		if tThr < 0 {
			tThr = *hThr
		}
		var gate eval.LevelGate
		if *levelGate < 0 {
			gate = eval.LevelGate{MinRmsDbForOnset: *levelGate, Enabled: true}
		}
		fmt.Print(eval.FormatTimeline(allObs, eval.CombineMode(*timelineMode), *alpha, *yThr, *hThr, tThr,
			eval.TimelineOpts{MaxRows: *timelineMaxRows, OnlyFlagged: *timelineOnlyFlagged, ShowTop: *showTop > 0, Gate: gate}))
	}

	if *outPath != "" {
		if err := dumpCompareJSON(*outPath, allObs, *yThr, *hThr, *alpha, thrs); err != nil {
			return err
		}
		fmt.Printf("\nFrameObs JSON → %s\n", *outPath)
	}
	return nil
}

// yamnetLabelsForCategory는 카테고리 소속 라벨 중 **합성(__...__)이 아닌** YAMNet 라벨을 반환한다.
func yamnetLabelsForCategory(cfg detect.EventDetectionConfig, cat string) []string {
	var out []string
	for _, c := range cfg.Categories {
		if c.Name != cat {
			continue
		}
		for _, cl := range c.Classes {
			l := cl.Label
			if strings.HasPrefix(l, "__") && strings.HasSuffix(l, "__") {
				continue // 합성 라벨(__scream_head__ 등) 제외
			}
			out = append(out, l)
		}
	}
	return out
}

// replayFrames는 한 클립을 리플레이하며 rec에 FrameObs를 누적한다(app.Run 재사용).
func replayFrames(rec *eval.FrameRecorder, wav, truth string, cfg detect.EventDetectionConfig,
	settings config.Settings, blockSize int, timeout time.Duration) error {
	src, err := audio.NewFileSourceFromWAV(wav, settings.AudioSampleRateHz, blockSize)
	if err != nil {
		return err
	}
	dur := src.DurationSeconds()
	windows := eval.PlanWindows(dur, settings.SedWindowSeconds, settings.SedHopSeconds)
	if windows <= 0 {
		return fmt.Errorf("클립이 너무 짧다(%.2fs)", dur)
	}
	settings.RingBufferSeconds = eval.PlanRingSeconds(dur, settings.RingBufferSeconds)

	rec.Clip = wav
	rec.Truth = truth
	rec.ResetFrame()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var m sed.Model = rec
	res := app.Run(ctx, app.Options{
		Settings: settings, Src: src, Model: m, DetectCfg: cfg, MaxWindows: windows,
	})
	if res.SedScores < windows {
		return fmt.Errorf("처리 프레임 %d < 계획 %d", res.SedScores, windows)
	}
	return nil
}

func dumpCompareJSON(path string, obs []eval.FrameObs, yThr, hThr, alpha float64, thrs []float64) error {
	type sweepRow struct {
		Mode   string  `json:"mode"`
		Thr    float64 `json:"thr"`
		Recall float64 `json:"recall_proxy"`
		FA     float64 `json:"fa_proxy"`
	}
	var sweeps []sweepRow
	for _, mode := range eval.AllCombineModes {
		for _, m := range eval.Sweep(obs, mode, alpha, thrs) {
			sweeps = append(sweeps, sweepRow{string(mode), m.Threshold, m.RecallProxy(), m.FAProxy()})
		}
	}
	out := map[string]any{
		"y_thr": yThr, "h_thr": hThr, "alpha": alpha,
		"clip_max":  eval.SummarizeByClip(obs),
		"confusion": eval.BuildConfusion(obs, yThr, hThr),
		"sweeps":    sweeps,
		"frames":    obs,
	}
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}
