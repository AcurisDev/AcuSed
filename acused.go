// Package acused는 AcuSed 음향 이벤트 인식 엔진의 공개 API다(GD-094).
//
// SEIREN(멀티센싱 상황 판단, Go)은 이 패키지를 import해서 소리 인식 결과(이벤트)를 받는다.
// 종합 판단은 SEIREN이 하고, 이 엔진은 소리에서 사건(비명·총성·유리·사이렌·경보·사고 등)과
// 위험 등급을 낸다.
//
//	rules, err := acused.LoadRules("configs/engine")
//	model, err := onnx.NewSED(onnx.SEDConfig{...})          // github.com/acurisdev/acused/backend/onnx
//	src, err := source.Device(source.DeviceConfig{...})      // github.com/acurisdev/acused/source
//	res, err := acused.Run(ctx, acused.Options{
//		Rules: rules, Features: acused.DefaultFeatures(),
//		Source: src, Model: model,
//		OnEvent: func(m acused.Message) { ... },               // ClassEvent·SeverityChange·AsrResult …
//	})
//
// 입력(Source)·추론 백엔드(Model)·출력(OnEvent 등)은 호출자가 넣는다 — 플랫폼마다 다르기 때문이다
// (platforms/<p>/). 엔진 코어는 internal/에 있고 CGO 없이 빌드된다.
//
// 엔진 입력 형식은 16 kHz mono float32로 고정이다. 장치의 실제 형식(48k·스테레오·int16·µ-law)은
// Source가 경계에서 바꿔 넣는다.
package acused

import (
	"context"
	"errors"
	"time"

	"github.com/acurisdev/acused/internal/app"
	"github.com/acurisdev/acused/internal/asr"
	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/composite"
	"github.com/acurisdev/acused/internal/config"
	"github.com/acurisdev/acused/internal/impulse"
	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/normalize"
	"github.com/acurisdev/acused/internal/rules"
	"github.com/acurisdev/acused/internal/sed"
	"github.com/acurisdev/acused/internal/segment"
	"github.com/acurisdev/acused/internal/siren"
)

// SampleRate는 엔진 고정 입력 샘플레이트(Hz)다.
const SampleRate = audio.EngineSampleRate

// 입력·백엔드·출력 인터페이스.
type (
	// Source는 오디오 입력이다. Start는 onBlock으로 (16k mono float32, stream_ts 초)를 넘기고 바로 반환한다.
	Source = audio.Source
	// ErrSource는 실행 중 끊김을 알리는 Source다(재접속·재시도 대상).
	ErrSource = audio.ErrSource
	// Model은 SED 추론 백엔드다(창 하나 → 클래스별 점수). 공통 구현은 backend/onnx.
	Model = sed.Model
	// AsrModel은 음성 키워드 인식 백엔드다. nil이면 동작 확인용 더미.
	AsrModel = asr.AsrModel
	// Notifier는 저장한 발화 구간(WAV) 알림을 받는다. nil이면 내부 집계만.
	Notifier = segment.Notifier
	// SegmentFile은 저장한 발화 구간 하나다.
	SegmentFile = segment.SegmentFile
	// RawChunk는 입력이 준 변환 전 원음 한 덩어리다(진단·모니터용, 지원하는 Source만 — RawTapper).
	RawChunk = audio.RawChunk
	// RawTapper는 변환 전 원음을 엿볼 수 있는 Source다(예: Ambarella compass_audio).
	RawTapper = audio.RawTapper
)

// 엔진이 내보내는 메시지. OnEvent로 오는 값은 이 타입들 중 하나다(type switch로 고른다).
type (
	Message        = msg.Message
	ClassEvent     = msg.ClassEvent     // 클래스(소리 종류)의 상태 전이: IDLE→ONSET→ACTIVE→DECAY
	SeverityChange = msg.SeverityChange // 종합 위험 등급 변화: NORMAL·ATTENTION·WARNING·EMERGENCY
	SeverityStatus = msg.SeverityStatus // 등급이 NORMAL이 아닐 때 프레임마다 현재 상태
	YamnetScores   = msg.YamnetScores   // 프레임마다 상위 클래스 점수
	AsrResult      = msg.AsrResult      // 음성 키워드 인식 결과
	SedScore       = msg.SedScore       // 프레임마다 원점수·음량(OnSedScore)
)

// Result는 실행이 끝났을 때의 요약(개수·마지막 등급·드롭·시스템 이벤트)이다.
type Result = app.Result

// Rules는 판정 규칙(detect·speech·asr·composite)이다.
type Rules = rules.Rules

// LoadRules는 판정 규칙을 읽는다. path가 디렉터리면 configs/engine 형식(파일 4개), 파일이면 한 파일의 섹션들.
func LoadRules(path string) (Rules, error) { return rules.Load(path) }

// DefaultRules는 설정 파일 없는 기본 규칙이다(카테고리 없음 — 이벤트가 나지 않는다).
func DefaultRules() Rules { return rules.Default() }

// Features는 기능 스위치다.
type Features struct {
	Normalize      bool // 소리가 있을 때만 모델 입력 사본을 목표 음량으로 키운다(GD-090)
	SirenDSP       bool // 음높이 궤적 사이렌 검출기(__siren_dsp__, GD-084)
	GunImpulse     bool // 총성 모양 순간음 검출기(__gun_impulse__, GD-088)
	Composite      bool // 복합 사건(Rules.Composite, GD-085/089)
	SpeechSegments bool // 발화 구간 컷팅 + WAV 저장(Speech FSM + Segment Extractor)
	ASR            bool // 발화 구간 음성 키워드 인식
}

// DefaultFeatures는 데모·운용 기본값이다(전부 켬).
func DefaultFeatures() Features {
	return Features{Normalize: true, SirenDSP: true, GunImpulse: true, Composite: true, SpeechSegments: true, ASR: true}
}

// Options는 Run 입력이다.
type Options struct {
	Rules    Rules
	Features Features

	Source   Source   // 필수
	Model    Model    // 필수. 호출자가 만들고 닫는다(io.Closer면 Run이 끝난 뒤 호출자가 Close)
	AsrModel AsrModel // Features.ASR일 때. nil이면 더미
	Notifier Notifier // nil이면 내부 집계

	RingBufferSeconds float64 // 0이면 기본값
	SegmentDir        string  // 발화 구간 WAV 저장 위치. 빈 값이면 임시 디렉터리

	// 출력 훅. 모두 nil 가능. 엔진을 막지 않게 빨리 반환해야 한다.
	OnEvent     func(Message)                                   // 이벤트(직렬화 호출 — 자체 락 불필요)
	OnSedScore  func(SedScore)                                  // 프레임마다 원점수·음량(SED goroutine에서 직접 호출)
	OnAsrStatus func(state string, segStart, segLatest float64) // ASR 진행 상태(goroutine-safe 필요)

	// MaxWindows>0이면 그만큼 처리하고 끝낸다(시험용). 0이면 ctx가 끝날 때까지.
	MaxWindows int
}

// Run은 엔진을 조립해 ctx가 끝날 때까지(또는 치명 오류로 스스로 멈출 때까지) 돈다.
// 설정 오류는 error로, 실행 결과는 Result로 돌려준다. Result.ShutdownTriggered면 치명 종료다.
func Run(ctx context.Context, o Options) (Result, error) {
	if o.Source == nil {
		return Result{}, errors.New("acused: Options.Source가 없다")
	}
	if o.Model == nil {
		return Result{}, errors.New("acused: Options.Model이 없다")
	}
	settings := config.Default()
	if o.RingBufferSeconds > 0 {
		settings.RingBufferSeconds = o.RingBufferSeconds
	}
	model, err := wrapModel(o.Model, o.Features, o.Rules, settings)
	if err != nil {
		return Result{}, err
	}
	segCfg := segment.DefaultConfig()
	segCfg.OutputDir = o.SegmentDir
	res := app.Run(ctx, app.Options{
		Settings:            settings,
		Src:                 o.Source,
		Model:               model,
		DetectCfg:           o.Rules.Detect,
		MaxWindows:          o.MaxWindows,
		PollSleep:           5 * time.Millisecond,
		OnEvent:             o.OnEvent,
		EnableSpeechFsm:     o.Features.SpeechSegments,
		SpeechCfg:           o.Rules.Speech,
		SegmentCfg:          segCfg,
		Notifier:            o.Notifier,
		EnableAsr:           o.Features.ASR,
		AsrModel:            o.AsrModel,
		AsrConfig:           o.Rules.Asr,
		AsrPreprocessConfig: o.Rules.AsrPreprocess,
		OnAsrStatus:         o.OnAsrStatus,
		OnSedScore:          o.OnSedScore,
	})
	return res, nil
}

// wrapModel은 기능 스위치대로 모델을 감싼다. 순서가 계약이다(GD-090):
// normalize(가장 안쪽) → siren → impulse → composite(가장 바깥).
//   - 정규화는 모델 입력 사본만 키운다 → 검출기들과 위험 가중치용 음량은 원본을 본다.
//   - composite는 안쪽 검출기의 합성 점수(__gun_impulse__ 등)를 성분으로 본다.
//
// 감싼 모델의 Close는 안쪽으로 위임되지만, 원래 모델을 닫는 것은 호출자 몫이다.
func wrapModel(m sed.Model, f Features, r Rules, s config.Settings) (sed.Model, error) {
	hop := int(s.SedHopSeconds*float64(s.AudioSampleRateHz) + 0.5)
	if f.Normalize {
		m = normalize.WrapModel(m, normalize.Config{})
	}
	if f.SirenDSP {
		m = siren.WrapModel(m, siren.DefaultConfig(), hop)
	}
	if f.GunImpulse {
		m = impulse.WrapModel(m, impulse.Config{}, hop)
	}
	if f.Composite {
		if len(r.Composite) == 0 {
			return nil, errors.New("acused: Features.Composite인데 규칙에 composite_events가 없다")
		}
		m = composite.WrapModel(m, r.Composite, s.SedHopSeconds)
	}
	return m, nil
}
