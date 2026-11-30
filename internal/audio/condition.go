package audio

import "math"

// 게인 단계(GD-102): 적응 뒤(16k mono) 소프트웨어 게인이 **새로 더하는 잡음·왜곡을 최소화**한다.
//
//	고역통과(HighpassHz, 게인 전) → 게인(Gain) → 피크 리미터(Limiter) 또는 [-1,1] 자르기
//
// 잡음 제거(NS)는 하지 않는다 — SED는 음성이 아닌 소리(사이렌·유리·총성·소음)가 대상이라 "잡음"을
// 지우면 이벤트도 지워진다. 여기서 하는 일은 게인 자체가 만드는 손해만 막는 것이다.
//   - 고역통과: CCTV 마이크 바닥 잡음의 약 47%가 80 Hz 아래(직류 +15 LSB, 25~98 Hz 웅웅거림 — 044 실측)인데
//     YAMNet 입력(log-mel 125 Hz~)에도 안 보이고 순간음 판정도 자체 100 Hz 고역통과를 거친다. 게인 전에 걷어
//     내면 잃는 정보 없이 키워지는 잡음(-2.7 dB)·헤드룸 낭비·무음 채움 경계의 직류 계단이 준다.
//   - 리미터: 게인 뒤 하드 클리핑은 큰 소리(정작 잡아야 할 비명·유리·총성)에 없던 고조파를 만든다. 피크가
//     LimiterCeiling을 넘을 때만 배율을 즉시 낮추고, 피크가 상한 근처(-1 dB 안)에 머무는 동안은 그 배율을
//     붙잡았다가(LimiterHold) 소리가 작아지면 천천히(LimiterRelease) 되돌린다 — 주기마다 배율이 흔들리지 않아
//     파형 모양이 유지되고, 작은 소리는 게인 그대로다. 미리보기(lookahead)가 없어 지연·stream_ts 영향이 없다.
//
// 기본(HighpassHz 0, Limiter false)은 예전과 같다: 게인 곱하고 [-1,1]로 자르기(Python --mic-gain).
const (
	LimiterCeiling = 0.891 // -1 dBFS: 리미터 출력 피크 상한
	LimiterRelease = 0.050 // 초: 리미터 배율이 1로 돌아가는 시간 상수
	LimiterHold    = 0.020 // 초: 피크가 상한 근처면 배율을 붙잡는 시간(50 Hz 한 주기 이상)
	limiterNear    = 0.891 // 상한의 -1 dB: 이보다 큰 피크는 "아직 큰 소리"로 보고 홀드를 이어 간다
)

// gainStage는 captureCore의 게인 단계다. 단일 goroutine 전용, 상태는 블록 사이에 이어진다.
type gainStage struct {
	gain float32
	hp   *biquad  // nil = 고역통과 끔
	lim  *limiter // nil = [-1,1] 자르기
	buf  []float32
}

// newGainStage는 할 일이 없으면(게인 1·고역통과 끔·리미터 끔) nil이다 — 입력 버퍼를 그대로 넘긴다.
func newGainStage(cfg CaptureConfig) *gainStage {
	gain := cfg.Gain
	if gain <= 0 {
		gain = 1
	}
	if gain == 1 && cfg.HighpassHz <= 0 && !cfg.Limiter {
		return nil
	}
	g := &gainStage{gain: float32(gain)}
	if cfg.HighpassHz > 0 {
		g.hp = newHighpass(cfg.HighpassHz, EngineSampleRate)
	}
	if cfg.Limiter {
		g.lim = newLimiter(LimiterCeiling, LimiterRelease, LimiterHold, EngineSampleRate)
	}
	return g
}

// process는 in을 건드리지 않고 내부 버퍼(다음 호출 때 덮어씀)에 결과를 담아 돌려준다.
func (g *gainStage) process(in []float32) []float32 {
	if cap(g.buf) < len(in) {
		g.buf = make([]float32, len(in))
	}
	out := g.buf[:len(in)]
	for i, v := range in {
		if g.hp != nil {
			v = g.hp.step(v)
		}
		v *= g.gain
		if g.lim != nil {
			v = g.lim.step(v)
		} else if v > 1 {
			v = 1
		} else if v < -1 {
			v = -1
		}
		out[i] = v
	}
	return out
}

// biquad는 2차 IIR(직접형 I, float64 상태)이다.
type biquad struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     float64
}

// newHighpass는 2차 버터워스 고역통과(RBJ Audio EQ Cookbook, Q=1/√2)다: fc에서 -3 dB, 아래로 12 dB/옥타브,
// 직류는 완전히 막는다.
func newHighpass(fc float64, fs int) *biquad {
	w := 2 * math.Pi * fc / float64(fs)
	cw, alpha := math.Cos(w), math.Sin(w)/math.Sqrt2 // sin(w)/(2Q), Q=1/√2 → 2Q=√2
	a0 := 1 + alpha
	return &biquad{
		b0: (1 + cw) / 2 / a0, b1: -(1 + cw) / a0, b2: (1 + cw) / 2 / a0,
		a1: -2 * cw / a0, a2: (1 - alpha) / a0,
	}
}

func (f *biquad) step(v float32) float32 {
	x := float64(v)
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	f.x2, f.x1 = f.x1, x
	f.y2, f.y1 = f.y1, y
	return float32(y)
}

// limiter는 순간 어택·홀드·지수 릴리스 피크 리미터다. |출력| ≤ ceiling을 보장한다.
type limiter struct {
	ceiling, rel float64
	holdN, hold  int     // 홀드 길이·남은 샘플
	g            float64 // 현재 배율(≤1)
}

func newLimiter(ceiling, releaseSec, holdSec float64, fs int) *limiter {
	return &limiter{ceiling: ceiling, rel: math.Exp(-1 / (releaseSec * float64(fs))), holdN: int(holdSec * float64(fs)), g: 1}
}

func (l *limiter) step(v float32) float32 {
	x := float64(v)
	a := math.Abs(x)
	if l.hold > 0 {
		l.hold--
	} else {
		l.g = 1 - (1-l.g)*l.rel // 1을 향해 천천히 복귀
	}
	if a*l.g > l.ceiling {
		l.g = l.ceiling / a // 넘는 순간 바로 낮춘다
	}
	if l.g < 1 && a*l.g >= l.ceiling*limiterNear {
		l.hold = l.holdN // 아직 상한 근처 — 배율을 붙잡는다
	}
	return float32(x * l.g)
}
