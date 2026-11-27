package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/siren"
)

// runSiren은 사이렌 검출기(027)를 WAV에 돌려 SED와 같은 0.48초 hop마다 점수를 낸다.
// 모델이 필요 없다(태그 무관). 소리 구간(창 rms ≥ --sound-db)에서 점수가 --thr 이상인 비율을 패턴별로 요약한다.
func runSiren(args []string) error {
	fs := flag.NewFlagSet("siren", flag.ContinueOnError)
	wavs := fs.String("wav", "", "WAV 경로들(쉼표 구분). 샘플레이트·채널은 엔진과 같은 경로로 적응")
	thr := fs.Float64("thr", 0.28, "발화로 셀 점수(siren 카테고리 onset과 같게)")
	soundDb := fs.Float64("sound-db", -46, "이보다 조용한 창은 집계에서 뺀다(dBFS)")
	csvPath := fs.String("csv", "", "프레임별 결과 CSV 출력 경로(선택)")
	window := fs.Float64("window", 0, "패턴 창 길이(초, 0=기본 4.0)")
	minTon := fs.Float64("min-tonality", 0, "배음 순도 하한(0=기본)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *wavs == "" {
		return fmt.Errorf("--wav가 필요합니다")
	}
	var w *csv.Writer
	if *csvPath != "" {
		f, err := os.Create(*csvPath)
		if err != nil {
			return err
		}
		defer f.Close()
		w = csv.NewWriter(f)
		defer w.Flush()
		_ = w.Write([]string{"file", "ts", "rms_db", "score", "sweep", "periodic", "steady", "coverage", "pitch_hz", "purity"})
	}
	cfg := siren.DefaultConfig()
	if *window > 0 {
		cfg.WindowSeconds = *window
	}
	if *minTon > 0 {
		cfg.MinTonality = *minTon
	}
	const sr, hop, win = 16000, 7680, 15360
	fmt.Printf("%-34s %6s %6s %7s %7s %7s %7s\n", "파일", "소리창", "발화", "sweep", "period", "steady", "최대")
	for _, p := range strings.Split(*wavs, ",") {
		p = strings.TrimSpace(p)
		x, err := audio.LoadWAVEngine(p)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		d := siren.New(cfg)
		pushed := 0
		var sound, fired, fSweep, fPer, fSteady int
		maxScore := 0.0
		for end := win; end <= len(x); end += hop {
			d.Push(x[pushed:end])
			pushed = end
			r := d.Score()
			var e float64
			for _, v := range x[end-win : end] {
				e += float64(v) * float64(v)
			}
			db := 10 * math.Log10(e/float64(win)+1e-20)
			ts := float64(end) / sr
			if w != nil {
				_ = w.Write([]string{filepath.Base(p), f2(ts), f2(db), f3(r.Score), f3(r.Sweep), f3(r.Periodic), f3(r.Steady), f3(r.Coverage), f2(r.PitchHz), f3(r.Purity)})
			}
			if db < *soundDb {
				continue
			}
			sound++
			maxScore = math.Max(maxScore, r.Score)
			if r.Score >= *thr {
				fired++
				switch r.Score {
				case r.Sweep:
					fSweep++
				case r.Periodic:
					fPer++
				default:
					fSteady++
				}
			}
		}
		pct := func(n int) string {
			if sound == 0 {
				return "-"
			}
			return fmt.Sprintf("%d%%", int(math.Round(100*float64(n)/float64(sound))))
		}
		fmt.Printf("%-34s %6d %6s %7s %7s %7s %7.2f\n", filepath.Base(p), sound, pct(fired), pct(fSweep), pct(fPer), pct(fSteady), maxScore)
	}
	return nil
}

func f2(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
func f3(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
