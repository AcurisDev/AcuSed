// Package platform은 플랫폼 main들(platforms/<p>/)이 함께 쓰는 설정 로더와 실행기다(GD-097).
//
// 플랫폼 설정 파일(config.yaml) 하나가 입력·백엔드·기능·출력을 정한다. 플래그는 --config와
// 시험용 덮어쓰기 몇 개뿐이다. 각 플랫폼 main은 쓸 수 있는 입력 종류만 정해서 Main을 부른다.
package platform

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Config는 플랫폼 설정 파일 내용이다. 상대 경로는 설정 파일이 있는 디렉터리 기준이다.
type Config struct {
	Platform string `yaml:"platform"` // 표시용(mac · ambarella · rockchip)
	Rules    string `yaml:"rules"`    // 판정 규칙: configs/engine 디렉터리 또는 한 파일

	Audio    AudioConfig    `yaml:"audio"`
	Backend  BackendConfig  `yaml:"backend"`
	Features FeaturesConfig `yaml:"features"`
	Speech   SpeechConfig   `yaml:"speech"`
	ASR      ASRConfig      `yaml:"asr"`
	Engine   EngineConfig   `yaml:"engine"`
	Output   OutputConfig   `yaml:"output"`

	dir string // 설정 파일 디렉터리(상대 경로 기준)
}

// AudioConfig는 입력이다. 어떤 source를 쓸 수 있는지는 플랫폼 main이 정한다.
type AudioConfig struct {
	Source string  `yaml:"source"` // device | file | ipnc | compass
	Gain   float64 `yaml:"gain"`   // 16k 변환 뒤 소프트웨어 게인 배율(1 = 그대로)
	// 게인 단계(GD-102): 게인 전 고역통과 Hz(0 = 끔), 게인 뒤 하드 클리핑 대신 피크 리미터.
	HighpassHz float64        `yaml:"highpass_hz"`
	Limiter    bool           `yaml:"limiter"`
	Dump       string         `yaml:"dump"` // 엔진이 받은 16k mono를 이 WAV로도 저장(진단, 빈 값이면 끔)
	Device     DeviceSection  `yaml:"device"`
	File       FileSection    `yaml:"file"`
	Ipnc       IpncSection    `yaml:"ipnc"`
	Compass    CompassSection `yaml:"compass"`
}

// DeviceSection은 OS 오디오 장치 입력이다(맥 CoreAudio, 리눅스 ALSA/PulseAudio, XVF3800 USB/I2S).
type DeviceSection struct {
	Name     string `yaml:"name"`     // 장치 이름(빈 값이면 기본 장치)
	Backend  string `yaml:"backend"`  // "" 자동 | alsa | pulseaudio | coreaudio
	Rate     int    `yaml:"rate"`     // 캡처 속도
	Channels int    `yaml:"channels"` // 캡처 채널 수(mono로 다운믹스)
	Dtype    string `yaml:"dtype"`    // int16 | float32
	Block    int    `yaml:"block"`    // 블록 프레임 수
}

// FileSection은 WAV 리플레이 입력이다.
type FileSection struct {
	Path  string `yaml:"path"`
	Block int    `yaml:"block"`
}

// IpncSection은 CCTV 카메라 앱 플러그인 오디오 입력이다.
type IpncSection struct {
	Addr string `yaml:"addr"` // 예: 127.0.0.1:60001 (빈 값이면 /tmp/plugin/port.conf의 AUDIO, 그것도 없으면 60001)
}

// CompassSection은 CPRO 플러그인 SDK(Compass, libcompass 1.3)의 compass_audio 입력이다(GD-099).
// 카메라 앱(ipnc)이 마이크를 요청한 속도의 PCM16으로 나눠 준다 — 플러그인은 리샘플하지 않는다.
type CompassSection struct {
	Rate  int    `yaml:"rate"`  // PCM 속도: 16000(기본) | 8000 | 48000 | 0(카메라 캡처 속도). 거부되면 0으로 다시 연다
	Mono  string `yaml:"mono"`  // mix(기본, (L+R)/2) | left(왼쪽만 — 카메라 G.711과 같음) | off(장치 채널 그대로, 엔진이 다운믹스)
	Queue int    `yaml:"queue"` // 라이브러리가 쥐고 있는 100ms 청크 수(0 = SDK 기본 32 = 3.2초)
}

// BackendConfig는 SED 추론 백엔드다(GD-095: 공통 onnx).
type BackendConfig struct {
	Type               string `yaml:"type"` // onnx | dummy(동작 확인용)
	Kind               string `yaml:"kind"` // waveform | logmel
	Model              string `yaml:"model"`
	ClassMap           string `yaml:"class_map"`
	ScreamHead         string `yaml:"scream_head"`
	ExpectedNumSamples int    `yaml:"expected_num_samples"`
	ForceBatchDim      bool   `yaml:"force_batch_dim"`
	Aggregation        string `yaml:"aggregation"`
	OrtLibrary         string `yaml:"ort_library"` // ORT 공유 라이브러리(빈 값이면 환경변수 ORT_DYLIB_PATH)
}

// FeaturesConfig는 검출기 스위치다.
type FeaturesConfig struct {
	Normalize  bool `yaml:"normalize"`
	SirenDSP   bool `yaml:"siren_dsp"`
	GunImpulse bool `yaml:"gun_impulse"`
	Composite  bool `yaml:"composite"`
}

// SpeechConfig는 발화 구간 컷팅·저장이다.
type SpeechConfig struct {
	Enabled    bool   `yaml:"enabled"`
	SegmentDir string `yaml:"segment_dir"` // 빈 값이면 임시 디렉터리
}

// ASRConfig는 음성 키워드 인식이다(발화 구간이 있어야 의미가 있다).
type ASRConfig struct {
	Enabled bool   `yaml:"enabled"`
	Backend string `yaml:"backend"` // onnx | dummy
	Model   string `yaml:"model"`
	Labels  string `yaml:"labels"`
}

// EngineConfig는 엔진 런타임 값이다.
type EngineConfig struct {
	RingBufferSeconds float64 `yaml:"ring_buffer_seconds"` // 0이면 기본값
}

// OutputConfig는 출력이다.
type OutputConfig struct {
	LogEvents  bool       `yaml:"log_events"`  // 콘솔에 이벤트 한 줄씩
	LogVerbose bool       `yaml:"log_verbose"` // 프레임마다(시끄러움)
	LogFile    string     `yaml:"log_file"`    // 로그(콘솔 출력 전부)를 이 파일로 — 크기 제한·회전 1개(빈 값이면 표준 에러)
	LogMaxMB   int        `yaml:"log_max_mb"`  // log_file 최대 크기(MB, 기본 5) — 넘으면 .1로 옮기고 새로 쓴다
	JSONL      string     `yaml:"jsonl"`       // 모든 메시지를 이 파일에 JSONL로
	Web        WebSection `yaml:"web"`
	ZMQ        ZMQSection `yaml:"zmq"`
}

// WebSection은 브라우저 모니터다.
type WebSection struct {
	Addr  string `yaml:"addr"`  // 예: ":8080" (빈 값이면 끔)
	Name  string `yaml:"name"`  // 머리글 장치 이름(빈 값이면 호스트 이름)
	Audio bool   `yaml:"audio"` // 저장한 발화 WAV 재생 허용(기본 끔 — 개인정보)
	// LiveAudio: 입력 원음(장치·SDK가 준 그대로의 PCM)을 화면에서 실시간으로 듣기(Play/Stop, GD-101).
	// 기본 끔 — 마이크가 그대로 네트워크로 나가는 경로다. 지원 입력: compass.
	LiveAudio bool `yaml:"live_audio"`
}

// ZMQSection은 발화 구간 알림 ZeroMQ PUSH다(-tags zmq).
type ZMQSection struct {
	Endpoint string `yaml:"endpoint"` // 빈 값이면 끔
	Bind     bool   `yaml:"bind"`
}

// Defaults는 설정 파일에 없는 키의 기본값이다.
func Defaults() Config {
	return Config{
		Audio: AudioConfig{
			Source: "device", Gain: 1,
			Device:  DeviceSection{Rate: 48000, Channels: 1, Dtype: "int16", Block: 1024},
			File:    FileSection{Block: 1024},
			Compass: CompassSection{Rate: 16000, Mono: "mix"},
		},
		Backend:  BackendConfig{Type: "onnx", Kind: "waveform", ExpectedNumSamples: 15360, ForceBatchDim: true, Aggregation: "max"},
		Features: FeaturesConfig{Normalize: true, SirenDSP: true, GunImpulse: true, Composite: true},
		Speech:   SpeechConfig{Enabled: true},
		ASR:      ASRConfig{Enabled: true, Backend: "onnx"},
		Output:   OutputConfig{LogEvents: true, LogMaxMB: 5, ZMQ: ZMQSection{Bind: true}},
	}
}

// Load는 설정 파일을 읽는다. 없는 키는 Defaults 값, 모르는 키는 오류(오타 방지).
func Load(path string) (Config, error) {
	c := Defaults()
	raw, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("config(%s): %w", path, err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return c, err
	}
	c.dir = filepath.Dir(abs)
	return c, c.validate()
}

func (c Config) validate() error {
	switch c.Audio.Source {
	case "device", "file", "ipnc", "compass":
	default:
		return fmt.Errorf("config: audio.source %q (device | file | ipnc | compass)", c.Audio.Source)
	}
	switch c.Audio.Compass.Mono {
	case "mix", "left", "off":
	default:
		return fmt.Errorf("config: audio.compass.mono %q (mix | left | off)", c.Audio.Compass.Mono)
	}
	switch c.Backend.Type {
	case "onnx", "dummy":
	default:
		return fmt.Errorf("config: backend.type %q (onnx | dummy)", c.Backend.Type)
	}
	if c.Rules == "" {
		return errors.New("config: rules(판정 규칙 경로)가 없다")
	}
	if c.ASR.Enabled && !c.Speech.Enabled {
		return errors.New("config: asr.enabled는 speech.enabled가 필요하다(발화 구간이 있어야 인식한다)")
	}
	return nil
}

// Path는 설정 파일 기준으로 p를 절대 경로로 바꾼다(빈 값·절대 경로는 그대로).
func (c Config) Path(p string) string {
	if p == "" || filepath.IsAbs(p) || c.dir == "" {
		return p
	}
	return filepath.Join(c.dir, p)
}

// YAML은 최종 적용 설정을 YAML로 돌려준다(--print-config).
func (c Config) YAML() string {
	b, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Sprintf("(설정 출력 실패: %v)", err)
	}
	return string(b)
}
