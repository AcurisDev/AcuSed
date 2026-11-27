package eval

// FrameRecorder — sed.Model 데코레이터로 프레임별 FrameObs를 손실 없이 기록한다(GD-078).
// distribution.go의 RecordingModel과 같은 패턴: 파이프라인·detect·app.Options 무수정.
// 헤드 클래스는 onnx.Model이 class_scores에 `__head_<class>__`(멀티라벨)·`__scream_head__`(scream)로
// 주입해 둔 것을 읽는다. YamnetScream은 합성 라벨(`__`)을 제외한 YAMNet 라벨들의 MAX.

import (
	"sort"
	"strings"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/sed"
)

// FrameRecorder는 한 리플레이의 프레임 관측을 누적한다.
// 단일 리플레이 스트림 전용(sed 루프가 Predict를 직렬 호출) — 자체 락 없음.
type FrameRecorder struct {
	Inner sed.Model
	// YamnetLabels는 positive 카테고리(human_scream_shout)에 속한 **YAMNet 라벨**들이다
	// (합성 __scream_head__는 제외하고 넘길 것 — YAMNet 단독 기준선을 공정하게 계산).
	YamnetLabels []string
	HopSeconds   float64
	// TopK>0이면 프레임마다 YAMNet 상위 K 클래스(합성 라벨 제외)를 YamnetTop에 담는다(022, --show-top).
	TopK int

	// 리플레이 전 세팅.
	Clip  string
	Truth string

	frame int
	Obs   *[]FrameObs
}

// Predict는 내부 모델에 위임하고 FrameObs를 기록한다(결과는 그대로 통과).
func (r *FrameRecorder) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	scores, err := r.Inner.Predict(pcm, sampleRate)
	if err != nil {
		return scores, err
	}
	// YAMNet-scream = 카테고리 소속 YAMNet 라벨 MAX.
	var y float64
	for _, lbl := range r.YamnetLabels {
		if v := scores[lbl]; v > y {
			y = v
		}
	}
	// 헤드 스코어: __head_<class>__ 전부 + __scream_head__(binary/scream).
	head := map[string]float64{}
	for k, v := range scores {
		if strings.HasPrefix(k, "__head_") && strings.HasSuffix(k, "__") {
			cls := strings.TrimSuffix(strings.TrimPrefix(k, "__head_"), "__")
			head[cls] = v
		}
	}
	if v, ok := scores[ScreamHeadLabelKey]; ok {
		head[HeadScreamKey] = v
	}
	if r.Obs != nil {
		fo := FrameObs{
			Clip: r.Clip, Frame: r.frame, StreamTs: float64(r.frame) * r.HopSeconds,
			YamnetScream: y, HeadScores: head, Truth: r.Truth,
			// RmsDbfs: SED 루프와 **동일한** audio.ComputeLevels로 계산(레벨 게이트 측정, 023).
			// pcm은 mono(엔진 고정 16k mono).
			RmsDbfs: audio.ComputeLevels(pcm, 1).RmsDbfs,
		}
		if r.TopK > 0 {
			fo.YamnetTop = topKLabels(scores, r.TopK)
		}
		*r.Obs = append(*r.Obs, fo)
	}
	r.frame++
	return scores, nil
}

// topKLabels는 class_scores에서 **합성 라벨(__)을 제외**한 상위 K를 점수 내림차순으로 반환한다.
func topKLabels(scores map[string]float64, k int) []ScoredLabel {
	all := make([]ScoredLabel, 0, len(scores))
	for lbl, v := range scores {
		if strings.HasPrefix(lbl, "__") && strings.HasSuffix(lbl, "__") {
			continue // 헤드 합성 라벨 제외 — YAMNet 원본 판단만
		}
		all = append(all, ScoredLabel{Label: lbl, Score: v})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Score != all[j].Score {
			return all[i].Score > all[j].Score
		}
		return all[i].Label < all[j].Label
	})
	if len(all) > k {
		all = all[:k]
	}
	return all
}

// ResetFrame은 새 클립 리플레이 전에 프레임 카운터를 0으로 되돌린다.
func (r *FrameRecorder) ResetFrame() { r.frame = 0 }

// ScreamHeadLabelKey는 onnx.ScreamHeadLabel("__scream_head__")과 같은 값이다.
// eval이 onnx(CGO)를 import하지 않도록 상수만 복제한다(값 일치는 프레임 기록에만 영향).
const ScreamHeadLabelKey = "__scream_head__"
