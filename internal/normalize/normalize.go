// Package normalize는 SED 모델(YAMNet) 입력만 조건부로 키우는 정규화 래퍼다(신규 설계 — 029 후속).
//
// 왜: 같은 소리도 작게 들어오면 모델이 덜 또렷하게 본다(로그 스펙트럼에서 특징이 바닥으로 눌림). 보드에서
// 스피커 총성이 피크 -10dBFS 근처는 돼야 잡혔다. 그렇다고 입력 게인을 올리면 잡음도 같이 커져 조용한 방의
// 마이크 잡음을 "차량"으로 오인했다(게인 255 실측). 그래서 **소리가 있을 때만**(최근 바닥 잡음보다
// GateDB 이상 클 때) 창을 목표 RMS로 키우고, 조용할 때는 그대로 둔다. 키우는 것은 모델에 넘기는 사본뿐 —
// 위험 가중치·레벨 게이트용 음량(sed 루프가 원본에서 계산)과 바깥 래퍼(사이렌·순간음)는 원본을 본다.
package normalize

import (
	"io"
	"math"
	"sort"
	"sync"

	"github.com/acurisdev/acused/internal/sed"
)

// Config는 정규화 설정이다. 0값은 기본값.
type Config struct {
	TargetDB  float64 // -20: 키울 때 목표 창 RMS(dBFS)
	MaxGainDB float64 // 20: 최대 증폭
	GateDB    float64 // 6: 바닥 잡음보다 이만큼 커야 키운다
	FloorWin  int     // 64: 바닥 추정에 쓰는 최근 창 수(0.48s hop → 약 30초)
	PeakLimit float64 // 0.9: 키운 뒤 피크 상한(잘림 방지)
}

func (c Config) withDefaults() Config {
	if c.TargetDB == 0 {
		c.TargetDB = -20
	}
	if c.MaxGainDB == 0 {
		c.MaxGainDB = 20
	}
	if c.GateDB == 0 {
		c.GateDB = 6
	}
	if c.FloorWin == 0 {
		c.FloorWin = 64
	}
	if c.PeakLimit == 0 {
		c.PeakLimit = 0.9
	}
	return c
}

// Model은 inner를 감싸 조건부로 키운 사본을 넘긴다.
type Model struct {
	inner sed.Model
	cfg   Config
	mu    sync.Mutex
	hist  []float64 // 최근 창 RMS(dB)
	buf   []float32
	// LastGainDB는 마지막 창에 적용한 증폭(dB, 0이면 그대로) — 관측·테스트용.
	LastGainDB float64
}

// WrapModel은 inner를 감싼다.
func WrapModel(inner sed.Model, cfg Config) *Model {
	return &Model{inner: inner, cfg: cfg.withDefaults()}
}

// Predict는 소리가 있으면 키운 사본으로, 없으면 원본으로 inner를 부른다. 입력 슬라이스는 바꾸지 않는다.
func (m *Model) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	var e, pk float64
	for _, v := range pcm {
		f := float64(v)
		e += f * f
		if a := math.Abs(f); a > pk {
			pk = a
		}
	}
	rms := 10 * math.Log10(e/math.Max(1, float64(len(pcm)))+1e-12)
	m.mu.Lock()
	floor := m.floorLocked()
	m.hist = append(m.hist, rms)
	if len(m.hist) > m.cfg.FloorWin {
		m.hist = m.hist[1:]
	}
	gain := 0.0
	if len(m.hist) >= 8 && rms >= floor+m.cfg.GateDB && rms < m.cfg.TargetDB {
		gain = math.Min(m.cfg.TargetDB-rms, m.cfg.MaxGainDB)
		if pk > 0 {
			gain = math.Min(gain, 20*math.Log10(m.cfg.PeakLimit/pk))
		}
		gain = math.Max(gain, 0)
	}
	m.LastGainDB = gain
	in := pcm
	if gain > 0 {
		if cap(m.buf) < len(pcm) {
			m.buf = make([]float32, len(pcm))
		}
		b := m.buf[:len(pcm)]
		g := float32(math.Pow(10, gain/20))
		for i, v := range pcm {
			b[i] = v * g
		}
		in = b
	}
	scores, err := m.inner.Predict(in, sampleRate)
	m.mu.Unlock()
	return scores, err
}

// floorLocked는 최근 창 RMS의 10번째 백분위(바닥 잡음 추정)다. 기록이 적으면 매우 낮게(=게이트 통과 안 함 방지 위해 -120).
func (m *Model) floorLocked() float64 {
	if len(m.hist) == 0 {
		return -120
	}
	s := append([]float64(nil), m.hist...)
	sort.Float64s(s)
	return s[len(s)/10]
}

// Close는 inner가 Closer면 닫는다(ONNX 세션 정리, GD-074).
func (m *Model) Close() error {
	if c, ok := m.inner.(io.Closer); ok {
		return c.Close()
	}
	return nil
}
