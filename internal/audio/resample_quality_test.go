package audio

// 리샘플러 품질 스펙 게이트(순수 Go, Python/fixture 의존 없음) — GD-068.
//
// 이 파일이 "진짜 게이트"다: 결함(안티앨리어싱 부실)을 지표로 **직접 기술**한다.
// 파일 리플레이·라이브 캡처가 공유하는 적응 경로의 스펙트럼 정확도를 잠근다.
//
// 배경(왜 이 테스트가 없어서 결함이 살아남았나): 기존 골든은 전부 **16k 입력**이라
// 리샘플러가 `ident` 패스스루로 빠져나가, 리샘플 코드를 한 줄도 통과하지 않았다.

import (
	"math"
	"testing"
)

// 출력 Nyquist(8kHz) 초과 순음 → 출력에 남은 에너지는 전부 앨리어싱 누출이다.
// 감쇠(dB, 클수록 좋음)를 반환한다.
func aliasAttenuationDB(t *testing.T, inRate int, freq float64, taps int) float64 {
	t.Helper()
	const amp = 0.5
	r := NewResampler(inRate, EngineSampleRate, taps, DefaultResampleBeta)
	out := r.Process(sineAt(inRate, freq, amp, inRate*2), nil) // 2초
	rms := rmsTail(out, len(out)/4)                            // 시작 전이 skip
	ref := amp / math.Sqrt2
	return 20 * math.Log10(ref/(rms+1e-15))
}

// 통과대역 순음의 RMS 상대오차(비율, 1.0 = +100%).
func passbandErr(t *testing.T, inRate int, freq float64, taps int) float64 {
	t.Helper()
	const amp = 0.5
	r := NewResampler(inRate, EngineSampleRate, taps, DefaultResampleBeta)
	out := r.Process(sineAt(inRate, freq, amp, inRate), nil)
	ref := amp / math.Sqrt2
	return (rmsTail(out, len(out)/4) - ref) / ref
}

// 절대 스펙: 10kHz 이상 신호의 앨리어싱 누출 ≤ -45dB.
//
// **왜 하한을 8kHz가 아니라 10kHz로 잡는가**: 전이대역은 0폭일 수 없으므로 "8kHz 바로 위에서
// -45dB"는 어떤 FIR로도 불가능하다. 기준으로 삼은 torchaudio 자신도 8.5kHz에서 -10.8dB뿐이고,
// 문서에 인용된 "torchaudio -45dB"라는 수치는 **10kHz 실측치**다(testdata/resample/stopband.json).
// 8.5k/9k 구간은 절대 스펙 대신 golden_test의 "torchaudio 이상" 상대 비교로 잠근다.
const aliasSpecDB = 45.0

func TestResamplerMeetsAliasSpec(t *testing.T) {
	rates := []int{48000, 44100, 24000}
	freqs := []float64{10000, 12000, 15000, 20000}
	for _, rate := range rates {
		for _, f := range freqs {
			if f >= float64(rate)/2 {
				continue // 입력 Nyquist 초과 — 표현 불가
			}
			got := aliasAttenuationDB(t, rate, f, DefaultResampleTaps)
			if got < aliasSpecDB {
				t.Errorf("%dHz→16k, %gHz alias 감쇠 %.1f dB < 스펙 %.0f dB", rate, f, got, aliasSpecDB)
			} else {
				t.Logf("%dHz→16k %5gHz: %6.1f dB", rate, f, got)
			}
		}
	}
}

// 통과대역 평탄성: 전이대역이 넓으면 8kHz 아래 실신호까지 깎아먹는다.
// 기본 32탭 시절 7kHz가 -24.6%(-2.5dB) 감쇠되던 것이 이 테스트의 직접 동기다.
func TestResamplerPassbandFlatness(t *testing.T) {
	const tol = 0.005 // ±0.5%
	for _, rate := range []int{48000, 44100, 24000} {
		for _, f := range []float64{1000, 4000, 7000} {
			e := passbandErr(t, rate, f, DefaultResampleTaps)
			if math.Abs(e) > tol {
				t.Errorf("%dHz→16k, 통과대역 %gHz 오차 %+.2f%% > ±%.1f%%", rate, f, e*100, tol*100)
			} else {
				t.Logf("%dHz→16k %4gHz: %+.3f%%", rate, f, e*100)
			}
		}
	}
}

// 회귀 테스트가 실제로 회귀를 잡는다는 증명: 구 기본값(32탭)은 스펙을 만족하지 **못한다**.
// 이 테스트가 깨지면 = 32탭이 갑자기 통과 = 측정 코드가 망가진 것이다.
func TestLegacy32TapsFailsSpec(t *testing.T) {
	got := aliasAttenuationDB(t, 48000, 10000, 32)
	if got >= aliasSpecDB {
		t.Fatalf("32탭 10kHz 감쇠가 %.1f dB — 스펙을 통과해버렸다. 측정 로직 확인 필요", got)
	}
	t.Logf("구 기본값 32탭 10kHz 감쇠 = %.1f dB (스펙 %.0f dB 미달 — 이것이 고친 결함)", got, aliasSpecDB)
}
