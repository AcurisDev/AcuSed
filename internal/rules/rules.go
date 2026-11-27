// Package rules는 엔진 판정 규칙(detect·speech·asr·composite)을 읽는다(GD-097).
//
// 경로가 디렉터리면 configs/engine 형식의 파일 4개를, 파일이면 예전처럼 한 YAML의 섹션들을 읽는다
// (평가 매니페스트·예전 설정 호환). 각 섹션 로더는 소비자 패키지의 것을 그대로 쓴다(GD-071) —
// 이 패키지는 어느 파일을 읽을지만 정한다.
package rules

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/acurisdev/acused/internal/asr"
	"github.com/acurisdev/acused/internal/composite"
	"github.com/acurisdev/acused/internal/detect"
	"github.com/acurisdev/acused/internal/speech"
)

// 디렉터리 형식의 파일 이름.
const (
	DetectFile    = "detect.yaml"
	SpeechFile    = "speech.yaml"
	AsrFile       = "asr.yaml"
	CompositeFile = "composite.yaml"
)

// Rules는 엔진 판정 규칙 전체다.
type Rules struct {
	Detect        detect.EventDetectionConfig
	Speech        speech.Config
	Asr           asr.Config
	AsrPreprocess asr.PreprocessConfig
	Composite     []composite.EventSpec // 비어 있으면 복합 사건 없음
}

// Default는 설정 파일 없이 쓰는 기본 규칙이다(detect는 카테고리 없음).
func Default() Rules {
	return Rules{
		Detect:        detect.DefaultConfig(),
		Speech:        speech.DefaultConfig(),
		Asr:           asr.DefaultConfig(),
		AsrPreprocess: asr.DefaultPreprocessConfig(),
	}
}

// Load는 path(디렉터리 또는 파일)에서 규칙을 읽는다. 빈 문자열이면 Default.
//   - 디렉터리: detect.yaml은 필수, speech·asr·composite는 없으면 기본값(섹션 없음과 같다).
//   - 파일: 한 파일에서 detect 최상위 키·speech_fsm·asr·composite_events 섹션을 읽는다.
func Load(path string) (Rules, error) {
	if path == "" {
		return Default(), nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return Default(), fmt.Errorf("rules: %w", err)
	}
	if !st.IsDir() {
		return loadFiles(path, path, path, path, true)
	}
	return loadFiles(
		filepath.Join(path, DetectFile), filepath.Join(path, SpeechFile),
		filepath.Join(path, AsrFile), filepath.Join(path, CompositeFile), false)
}

func loadFiles(detectPath, speechPath, asrPath, compositePath string, single bool) (Rules, error) {
	r := Default()
	var err error
	if r.Detect, err = detect.LoadConfigFromYAML(detectPath); err != nil {
		return Default(), fmt.Errorf("rules: detect(%s): %w", detectPath, err)
	}
	if single || exists(speechPath) {
		if r.Speech, err = speech.LoadFromYAML(speechPath); err != nil {
			return Default(), fmt.Errorf("rules: speech(%s): %w", speechPath, err)
		}
	}
	if single || exists(asrPath) {
		if r.Asr, r.AsrPreprocess, err = asr.LoadFromYAML(asrPath); err != nil {
			return Default(), fmt.Errorf("rules: asr(%s): %w", asrPath, err)
		}
	}
	if single || exists(compositePath) {
		if r.Composite, err = composite.LoadFromYAML(compositePath); err != nil {
			return Default(), fmt.Errorf("rules: composite(%s): %w", compositePath, err)
		}
	}
	return r, nil
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
