// Package segment — Speech segment 추출 스테이지(신규 설계, 포팅 아님; PRD §6.5/§6.7, GD-032~036).
//
// segment_cmd(GD-030, Speech FSM GD-031 생산)를 소비해 RingBuffer에서 [start,end] 오디오를
// 추출하고 .tmp→rename 원자적 WAV로 저장한 뒤, Notifier(예: ZeroMQ PUSH, -tags zmq)로 파일
// 경로를 알린다. 오디오는 RingBuffer로만 공유하며 큐로 흐르지 않는다(CLAUDE.md 핵심 계약).
//
// 추출 로직은 구체 ZeroMQ가 아니라 Notifier 인터페이스에만 의존해 tag-free·CGO-free로 유지되며,
// -race로 전면 단위 테스트된다(GD-033).
package segment

// Config는 Segment Extractor 스테이지 설정이다(GD-032~036).
type Config struct {
	// OutputDir는 세그먼트 WAV 출력 디렉터리다(""면 현재 작업 디렉터리).
	OutputDir string
	// FilePrefix는 파일명 접두사다. 스킴: <prefix>_<startMs>_<endMs>.wav (GD-036).
	FilePrefix string
	// SampleRateHz는 엔진 고정 샘플레이트다(16000). WAV 헤더·경계 계산에 사용.
	SampleRateHz int
	// AllowPartial=true면 요청 구간이 링에서 일부 덮여쓰였을 때 available과의 교집합만 저장한다.
	// 교집합이 완전히 비면(전부 과거) skip + AUDIO_ERROR로 관측한다(GD-034 C-1).
	AllowPartial bool
	// MaxFutureWaitSeconds는 EndTs가 아직 미래일 때(lookahead>newest) 채워지길 기다리는 최대 시간이다.
	// 그 안에 못 채우면 available newest로 clamp한다. ctx 취소는 즉시 존중(무한 대기 금지, GD-034 C-2).
	MaxFutureWaitSeconds float64
	// FuturePollSeconds는 미래 대기 시 폴링 간격이다.
	FuturePollSeconds float64
	// FsyncBeforeRename=true면 .tmp를 fsync한 뒤 rename한다(내구성, GD-036 E).
	FsyncBeforeRename bool
}

// DefaultConfig는 기본 설정을 반환한다.
func DefaultConfig() Config {
	return Config{
		OutputDir:            "",
		FilePrefix:           "seg",
		SampleRateHz:         16000,
		AllowPartial:         true,
		MaxFutureWaitSeconds: 0.5,
		FuturePollSeconds:    0.02,
		FsyncBeforeRename:    true,
	}
}
