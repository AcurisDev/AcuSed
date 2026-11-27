package audio

// 리샘플러 torchaudio 교차검증 골든 — GD-068.
//
// **판정 기준이 다른 골든과 의도적으로 다르다.** detect/asr 골든은 Python 원본을 1:1 포팅했으므로
// ±1e-4 같은 tight tolerance가 맞다. 그러나 리샘플러는 **포팅이 아니라 독립 구현**이다:
// torchaudio는 Hann 창 sinc 보간(`sinc_interp_hann`, width=6, rolloff=0.99), Go는 Kaiser
// windowed-sinc 폴리페이즈. 임펄스 응답이 다르므로 **샘플 단위 일치는 원리적으로 불가능**하다.
//
// 그래서 "설계 차이에 둔감 + gross error에 민감"한 지표로 잠근다:
//   - 대역별 에너지비(≤6kHz는 tight, 6~8kHz는 롤오프가 정당하게 달라 loose)
//   - 포락(프레임 RMS) 상관 — 타이밍/드롭아웃 게이트. group delay 차이에 둔감
//   - 앨리어싱 감쇠는 "모든 프로브에서 torchaudio 이상"(TestResampleStopbandBeatsTorchaudio)
//
// **원파형 상호상관을 주 지표로 쓰지 않는 이유**: 두 필터의 group delay 차이는 정수 샘플이
// 아니라 **분수 샘플**이라, 정수 lag 정렬로는 고역 성분의 위상이 맞지 않는다. 실측상 1kHz
// 순음은 0.998이지만 5kHz까지 성분이 있는 신호는 0.07까지 떨어진다 — 결함이 아니라 지표의
// 한계다. 크기(magnitude) 영역 비교가 서로 다른 설계의 필터를 대조하는 표준적 방법이고,
// 타이밍 감시는 지연에 둔감한 포락 상관이 담당한다.
//
// fixture 생성: `conda activate py310 && python3 tools/golden/gen_resample_golden.py`

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/cmplx"
	"os"
	"path/filepath"
	"testing"
)

const resampleGoldenDir = "../../testdata/resample"

type resampleManifest struct {
	Reference struct {
		Torch      string `json:"torch"`
		Torchaudio string `json:"torchaudio"`
		Method     string `json:"method"`
	} `json:"reference"`
	Scenarios []struct {
		Scenario   string `json:"scenario"`
		InRateHz   int    `json:"in_rate_hz"`
		OutRateHz  int    `json:"out_rate_hz"`
		InSamples  int    `json:"in_samples"`
		OutSamples int    `json:"out_samples"`
		Kind       string `json:"kind"`
		Note       string `json:"note"`
	} `json:"scenarios"`
}

type stopbandRef struct {
	AttenuationDB map[string]map[string]float64 `json:"attenuation_db"`
}

func readF32(t *testing.T, path string) []float32 {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	out := make([]float32, len(raw)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return out
}

// ---- 스펙트럼 도구(테스트 전용, 순수 Go) ----

// fftPow2는 길이가 2의 거듭제곱인 복소 배열을 제자리 FFT한다(반복 radix-2).
// logmel의 fft512는 512 고정이라 재사용할 수 없어(길이가 시나리오마다 다름) 테스트 로컬로 둔다.
func fftPow2(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for length := 2; length <= n; length <<= 1 {
		ang := -2 * math.Pi / float64(length)
		wl := cmplx.Rect(1, ang)
		for i := 0; i < n; i += length {
			w := complex(1, 0)
			for j := 0; j < length/2; j++ {
				u, v := a[i+j], a[i+j+length/2]*w
				a[i+j], a[i+j+length/2] = u+v, u-v
				w *= wl
			}
		}
	}
}

// bandEnergy는 x(rate Hz)의 [lo,hi) 대역 에너지를 반환한다(Hann 창 + 2의 거듭제곱 zero-pad).
func bandEnergy(x []float32, rate int, lo, hi float64) float64 {
	n := 1
	for n < len(x) {
		n <<= 1
	}
	buf := make([]complex128, n)
	for i, v := range x {
		w := 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(len(x)-1))) // Hann
		buf[i] = complex(float64(v)*w, 0)
	}
	fftPow2(buf)
	binHz := float64(rate) / float64(n)
	var e float64
	for k := 0; k < n/2; k++ {
		f := float64(k) * binHz
		if f >= lo && f < hi {
			m := cmplx.Abs(buf[k])
			e += m * m
		}
	}
	return e
}

// envelope는 frame 샘플 단위 RMS 포락을 만든다(타이밍 구조 비교용, 위상 무관).
func envelope(x []float32, frame int) []float32 {
	out := make([]float32, 0, len(x)/frame+1)
	for off := 0; off < len(x); off += frame {
		end := off + frame
		if end > len(x) {
			end = len(x)
		}
		var s float64
		for _, v := range x[off:end] {
			s += float64(v) * float64(v)
		}
		out = append(out, float32(math.Sqrt(s/float64(end-off))))
	}
	return out
}

// bestLagCorr는 ±maxLag 범위에서 두 신호의 최대 정규화 상호상관과 그때의 lag를 반환한다.
// 필터 설계마다 group delay가 다르므로 **상수 시프트는 설계 차이**로 보고 허용한다.
func bestLagCorr(a, b []float32, maxLag int) (float64, int) {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	// 가장자리 전이 구간은 제외하고 중앙부만 본다.
	lo, hi := n/8, n-n/8
	best, bestLag := -2.0, 0
	for lag := -maxLag; lag <= maxLag; lag++ {
		var sab, saa, sbb float64
		for i := lo; i < hi; i++ {
			j := i + lag
			if j < 0 || j >= len(b) {
				continue
			}
			av, bv := float64(a[i]), float64(b[j])
			sab += av * bv
			saa += av * av
			sbb += bv * bv
		}
		if saa == 0 || sbb == 0 {
			continue
		}
		c := sab / math.Sqrt(saa*sbb)
		if c > best {
			best, bestLag = c, lag
		}
	}
	return best, bestLag
}

// ---- 판정 파라미터(근거는 파일 상단 주석 + testdata/resample/README.md) ----

// 두 설계가 모두 평탄한 구간(≤6kHz)만 tight하게 비교한다. 실측 torchaudio 응답:
// 1k~5.5kHz는 ±0.04dB로 평탄하지만 6kHz -0.13dB → 6.5kHz -0.67dB → 7kHz -1.78dB →
// 7.5kHz -3.67dB로 롤오프한다(rolloff=0.99 + Hann width=6). Go(Kaiser 128탭)는 7kHz에서도
// -0.02%로 평탄하다. 즉 6kHz 위의 차이는 **결함이 아니라 설계 선택의 차이**이므로,
// 그 구간에 tight tolerance를 걸면 영원히 red다.
var passbandBands = []struct{ lo, hi float64 }{
	{0, 500}, {500, 1000}, {1000, 2000}, {2000, 4000}, {4000, 5000}, {5000, 6000},
}

const (
	rolloffLoHz = 6000.0 // 이 위부터는 설계 차이 구간
	rolloffHiHz = 8000.0

	bandTolDB       = 0.5 // ≤6kHz 대역 에너지비 허용(dB)
	rolloffBandTolD = 6.0 // 6~8kHz: 롤오프 차이 상한(Go가 더 평탄 → 양수 쪽으로 벌어진다)

	// 신호 전체 에너지 대비 이 값 아래인 대역은 **수치 잡음 바닥**이라 비교 대상이 아니다.
	// (실측: 1kHz 순음의 2~4kHz 대역은 전체 대비 -148dB — 두 구현의 잡음 바닥을 비교하는 꼴)
	bandFloorDB = -60.0

	minCorr    = 0.99 // tone 시나리오 파형 상관
	maxCorrLag = 8    // 출력(16k) 샘플 기준 group delay 차이 허용

	envFrame   = 160  // 10ms @16k
	minEnvCorr = 0.99 // modulated 시나리오 포락 상관
)

func TestResampleGoldenVsTorchaudio(t *testing.T) {
	mfRaw, err := os.ReadFile(filepath.Join(resampleGoldenDir, "manifest.json"))
	if err != nil {
		t.Skipf("리샘플 골든 없음(생성: tools/golden/gen_resample_golden.py): %v", err)
	}
	var mf resampleManifest
	if err := json.Unmarshal(mfRaw, &mf); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	t.Logf("기준: torch %s / torchaudio %s — %s", mf.Reference.Torch, mf.Reference.Torchaudio, mf.Reference.Method)

	for _, sc := range mf.Scenarios {
		t.Run(sc.Scenario, func(t *testing.T) {
			dir := filepath.Join(resampleGoldenDir, sc.Scenario)
			in := readF32(t, filepath.Join(dir, "input.f32"))
			want := readF32(t, filepath.Join(dir, "expected.f32"))
			if len(in) != sc.InSamples || len(want) != sc.OutSamples {
				t.Fatalf("fixture 길이 불일치: in %d(want %d) out %d(want %d)",
					len(in), sc.InSamples, len(want), sc.OutSamples)
			}

			// 라이브/파일이 공유하는 바로 그 적응 경로로 리샘플한다.
			got, err := adaptToEngineRate(in, sc.InRateHz, 1024)
			if err != nil {
				t.Fatal(err)
			}

			// 1) 길이(비율 정확성).
			if d := len(got) - len(want); d < -2 || d > 2 {
				t.Errorf("출력 길이 %d, torchaudio %d (허용 ±2)", len(got), len(want))
			}

			// 2) 대역별 에너지비. 전체 에너지 대비 바닥 이하 대역은 건너뛴다.
			totalG := bandEnergy(got, sc.OutRateHz, 0, float64(sc.OutRateHz)/2)
			totalW := bandEnergy(want, sc.OutRateHz, 0, float64(sc.OutRateHz)/2)
			for _, b := range passbandBands {
				eg := bandEnergy(got, sc.OutRateHz, b.lo, b.hi)
				ew := bandEnergy(want, sc.OutRateHz, b.lo, b.hi)
				gRel := 10 * math.Log10((eg+1e-30)/(totalG+1e-30))
				wRel := 10 * math.Log10((ew+1e-30)/(totalW+1e-30))
				if gRel < bandFloorDB && wRel < bandFloorDB {
					continue // 양쪽 다 잡음 바닥 — 비교 무의미
				}
				d := 10 * math.Log10((eg+1e-20)/(ew+1e-20))
				if math.Abs(d) > bandTolDB {
					t.Errorf("대역 %.0f~%.0fHz 에너지비 %+.2f dB > ±%.1f dB", b.lo, b.hi, d, bandTolDB)
				}
			}
			// 6~8kHz는 설계 차이가 정당하게 드러나는 구간 — 느슨히 본다.
			// 여기도 잡음 바닥 가드가 필요하다: 대역제한 시나리오(≤5kHz)는 이 대역에 실제
			// 내용이 없어, 가드가 없으면 두 구현의 잡음 바닥을 비교하게 된다.
			egR := bandEnergy(got, sc.OutRateHz, rolloffLoHz, rolloffHiHz)
			ewR := bandEnergy(want, sc.OutRateHz, rolloffLoHz, rolloffHiHz)
			gRelR := 10 * math.Log10((egR+1e-30)/(totalG+1e-30))
			wRelR := 10 * math.Log10((ewR+1e-30)/(totalW+1e-30))
			if gRelR >= bandFloorDB || wRelR >= bandFloorDB {
				d := 10 * math.Log10((egR+1e-20)/(ewR+1e-20))
				t.Logf("롤오프 대역 %.0f~%.0fHz: %+.2f dB (Go가 더 평탄한 것이 정상)", rolloffLoHz, rolloffHiHz, d)
				if math.Abs(d) > rolloffBandTolD {
					t.Errorf("롤오프 대역 %.0f~%.0fHz 에너지비 %+.2f dB > ±%.1f dB", rolloffLoHz, rolloffHiHz, d, rolloffBandTolD)
				}
			}

			// 3) 시나리오 종류별 시간영역 게이트.
			switch sc.Kind {
			case "tone":
				// 저역 순음은 분수 group delay 영향이 작아 원파형 상관이 유효하다.
				c, lag := bestLagCorr(got, want, maxCorrLag)
				t.Logf("파형 상관 %.5f (lag %d 샘플)", c, lag)
				if c < minCorr {
					t.Errorf("파형 상관 %.5f < %.2f (lag %d)", c, minCorr, lag)
				}
			case "modulated":
				// 포락 상관: 지연에 둔감하면서 타이밍 붕괴·드롭아웃은 잡는다.
				c, lag := bestLagCorr(envelope(got, envFrame), envelope(want, envFrame), 2)
				t.Logf("포락 상관 %.5f (lag %d 프레임)", c, lag)
				if c < minEnvCorr {
					t.Errorf("포락 상관 %.5f < %.2f", c, minEnvCorr)
				}
			}
		})
	}
}

// 앨리어싱 감쇠가 모든 프로브 주파수에서 torchaudio 이상인지.
// 절대 스펙(TestResamplerMeetsAliasSpec, ≥10kHz -45dB)이 커버하지 못하는 전이대역
// (8.5k/9k — torchaudio 자신도 -10.8/-16.8dB뿐)을 상대 비교로 잠근다.
func TestResampleStopbandBeatsTorchaudio(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(resampleGoldenDir, "stopband.json"))
	if err != nil {
		t.Skipf("stopband 골든 없음: %v", err)
	}
	var ref stopbandRef
	if err := json.Unmarshal(raw, &ref); err != nil {
		t.Fatalf("stopband.json: %v", err)
	}
	for rateStr, per := range ref.AttenuationDB {
		var rate int
		if _, err := fmt.Sscan(rateStr, &rate); err != nil {
			t.Fatalf("rate %q: %v", rateStr, err)
		}
		for freqStr, wantDB := range per {
			var freq float64
			if _, err := fmt.Sscan(freqStr, &freq); err != nil {
				t.Fatalf("freq %q: %v", freqStr, err)
			}
			gotDB := aliasAttenuationDB(t, rate, freq, DefaultResampleTaps)
			if gotDB < wantDB {
				t.Errorf("%dHz→16k %gHz: Go %.1f dB < torchaudio %.1f dB", rate, freq, gotDB, wantDB)
			} else {
				t.Logf("%dHz→16k %5gHz: Go %6.1f dB ≥ torchaudio %5.1f dB", rate, freq, gotDB, wantDB)
			}
		}
	}
}
