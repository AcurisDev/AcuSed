package main

import (
	"flag"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/impulse"
)

// runImpulse는 총성 순간음 검출기(029)를 WAV에 돌려 순간음 목록·점수 분포와 0.48초 창 발화율을 낸다(모델 불필요).
func runImpulse(args []string) error {
	fs := flag.NewFlagSet("impulse", flag.ContinueOnError)
	wavs := fs.String("wav", "", "WAV 경로들(쉼표 구분). 경로@시작-끝 으로 구간 지정 가능")
	thr := fs.Float64("thr", 0.5, "강한 순간음으로 셀 점수")
	list := fs.Bool("list", false, "순간음을 하나씩 출력")
	jump := fs.Float64("jump", 0, "후보 점프 기준 dB(0=기본 18)")
	loudLo := fs.Float64("loud-lo", 0, "크기 점수 시작 점프 dB(0=기본 18)")
	loudHi := fs.Float64("loud-hi", 0, "크기 점수 만점 점프 dB(0=기본 26)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *wavs == "" {
		return fmt.Errorf("--wav가 필요합니다")
	}
	const sr, hop = 16000, 7680
	fmt.Printf("%-44s %5s %6s %6s %8s\n", "파일", "순간음", "강함", "창발화", "점수중앙")
	for _, spec := range strings.Split(*wavs, ",") {
		p, a, b := strings.TrimSpace(spec), 0.0, math.Inf(1)
		if i := strings.LastIndex(p, "@"); i > 0 {
			fmt.Sscanf(p[i+1:], "%g-%g", &a, &b)
			p = p[:i]
		}
		x, err := audio.LoadWAVEngine(p)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		lo := int(a * sr)
		hi := len(x)
		if !math.IsInf(b, 1) && int(b*sr) < hi {
			hi = int(b * sr)
		}
		x = x[lo:hi]
		d := impulse.New(impulse.Config{JumpDB: *jump, LoudLoDB: *loudLo, LoudHiDB: *loudHi})
		var all []impulse.Impulse
		seen := map[float64]bool{}
		frames, fired := 0, 0
		for end := hop; end <= len(x); end += hop {
			d.Push(x[end-hop : end])
			r := d.Score()
			frames++
			if r.Score >= *thr {
				fired++
			}
			for _, im := range d.Recent() {
				if !seen[im.T] {
					seen[im.T] = true
					all = append(all, im)
				}
			}
		}
		strong := 0
		var sc []float64
		for _, im := range all {
			sc = append(sc, im.Score)
			if im.Score >= *thr {
				strong++
			}
			if *list {
				fmt.Printf("    t=%6.2fs peak %6.1f jump %5.1f rise %5.2fms crest %5.1f cen %6.0f hi %.2f → %.2f\n",
					im.T+a, im.PeakDB, im.JumpDB, im.RiseMs, im.CrestDB, im.Centroid, im.HiRatio, im.Score)
			}
		}
		med := 0.0
		if len(sc) > 0 {
			med = percentile(sc, 0.5)
		}
		name := filepath.Base(p)
		if a > 0 || !math.IsInf(b, 1) {
			name += fmt.Sprintf("@%g-%g", a, b)
		}
		fmt.Printf("%-44s %5d %6d %5.0f%% %8.2f\n", name, len(all), strong, 100*float64(fired)/math.Max(1, float64(frames)), med)
	}
	return nil
}

func percentile(v []float64, q float64) float64 {
	s := append([]float64(nil), v...)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s[int(q*float64(len(s)-1))]
}
