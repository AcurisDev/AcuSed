package rules

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// configs/engine(4개 파일)로 읽은 규칙이 예전 한 파일 형식으로 읽은 것과 완전히 같아야 한다(분할로 동작 불변).
func TestEngineDirEqualsSingleFile(t *testing.T) {
	dir := filepath.Join("..", "..", "configs", "engine")
	fromDir, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	// 4개 파일을 이어 붙여 한 파일을 만든다(분할 이전 형식).
	var all []byte
	for _, f := range []string{DetectFile, SpeechFile, AsrFile, CompositeFile} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		all = append(append(all, b...), '\n')
	}
	single := filepath.Join(t.TempDir(), "event_detection.yaml")
	if err := os.WriteFile(single, all, 0o644); err != nil {
		t.Fatal(err)
	}
	fromFile, err := Load(single)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromDir, fromFile) {
		t.Fatal("디렉터리 형식과 한 파일 형식의 규칙이 다르다")
	}
	if len(fromDir.Detect.Categories) == 0 || len(fromDir.Composite) == 0 || len(fromDir.Speech.EvidenceLabels) == 0 {
		t.Fatalf("섹션이 비었다: categories=%d composite=%d speech labels=%d",
			len(fromDir.Detect.Categories), len(fromDir.Composite), len(fromDir.Speech.EvidenceLabels))
	}
}

func TestLoadEmptyAndMissing(t *testing.T) {
	r, err := Load("")
	if err != nil || len(r.Detect.Categories) != 0 {
		t.Fatalf("빈 경로 = 기본값이어야 함: err=%v", err)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("없는 경로인데 오류 없음")
	}
	// detect.yaml 없는 디렉터리는 오류
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("detect.yaml 없는 디렉터리인데 오류 없음")
	}
}
