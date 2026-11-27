// Package onnx는 공통 추론 백엔드(ONNX Runtime, CPU)다(GD-095). -tags onnx(CGO)로 빌드해야 실제로 동작하고,
// 태그 없이 빌드하면 생성 함수가 오류를 돌려준다(코어는 CGO 없이 빌드되게).
//
// ORT 공유 라이브러리는 LibraryPath(또는 환경변수 ORT_DYLIB_PATH)로 지정한다. 모든 모델을 닫은 뒤
// 프로세스를 끝내기 전에 Shutdown을 한 번 부른다(빠뜨리면 ORT 정적 소멸자가 abort한다, GD-074).
package onnx

// SEDConfig는 SED 모델(YAMNet 계열) 설정이다.
type SEDConfig struct {
	Kind               string // "waveform"(기본, 파형 입력) | "logmel"(log-mel 입력 CNN)
	ModelPath          string
	ClassMapPath       string
	ScreamHeadPath     string // 비명 전용 헤드(GD-076). 빈 값이면 끔(waveform에서만)
	ExpectedNumSamples int    // 고정 입력 길이(기본 15360)
	ForceBatchDim      bool   // (1,N)으로 넣기
	Aggregation        string // 시간축 집계: "max"(기본) | "mean"
	LibraryPath        string // ORT 공유 라이브러리. 빈 값이면 ORT_DYLIB_PATH
}

// ASRConfig는 음성 키워드 인식(NeMo 계열) 모델 설정이다.
type ASRConfig struct {
	ModelPath   string
	LabelsPath  string // 빈 값이면 <모델 이름>.labels.json
	Language    string // 빈 값이면 "ko"
	LibraryPath string
}
