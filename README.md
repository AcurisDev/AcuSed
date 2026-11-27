# AcuSed

실시간 **음향 이벤트 인식 엔진**(Go). 주변 소리에서 비명·총성·유리 파손·사이렌·경보·차량 사고 같은 사건과 종합 위험 등급을 낸다.
멀티센싱(소리 + 모션) 상황 판단 시스템 **SEIREN**의 소리 모듈로 쓰인다 — SEIREN(Go)이 이 모듈을 import하고, 종합 판단은 SEIREN이 한다.

Python으로 프로토타이핑한 엔진(`acu_sed`, `Python/src/` — 참조 전용)을 Go로 옮긴 것이다. 옮긴 것은 문법이 아니라 계약과 상태 전이의 동등성이며, parity 골든 테스트로 지킨다.

- 저장소: `git@github.com:AcurisDev/AcuSed.git`(비공개) · Go 모듈 `github.com/acurisdev/acused` · Go 1.25 이상
- 결정 기록: [GD-094~097](docs/decisions.md)(2026-11-27 재구성)

## 구조

```text
AcuSed/
  acused.go              ★ 공개 API(package acused) — SEIREN이 import: Run · Options · Features · LoadRules · 메시지 타입
  source/                입력: File · Device(-tags live: CoreAudio/ALSA, XVF3800) · Ipnc(CCTV 플러그인 오디오) · WithDump
  backend/onnx/          공통 추론 백엔드(ONNX Runtime CPU, -tags onnx) — 플랫폼 전용(RKNN 등)은 나중에(GD-095)
  sink/                  출력: Console · JSONL · Fanout, sink/web(브라우저 모니터), sink/zmq(-tags zmq)
  internal/              엔진 코어(CGO 없음) — rt·audio·sed·detect·speech·segment·asr·composite·impulse·siren·
                         normalize·logmel·msg·config·rules·app(파이프라인)·platform(플랫폼 main 공통 실행기)·eval·web
  configs/engine/        판정 규칙: detect.yaml(Python 스키마) · speech.yaml · asr.yaml · composite.yaml
  platforms/
    mac/                 개발 — main · config.yaml · build.sh · README · ASSETS.md · assets/(git 제외)
    ambarella/           CCTV SED 플러그인(CV72) — main · config.yaml(CCTV) · config-devboard.yaml · build.sh ·
                         make_bundle.sh · run.sh · README · ASSETS.md · assets/(git 제외)
    rockchip/            SEIREN 메인 보드 — 자리만(README)
  cmd/acused-eval/       튜닝·회귀 하네스 · cmd/acused-smoke/ 정해진 프레임만 돌리는 스모크
  testdata/              parity 골든·평가 매니페스트
  tools/                 골든 생성기(Python 원본 import만) · 평가 스크립트
  Python/src/            포팅 원본(참조 전용, 변경 금지)
  docs/                  handoff · decisions(GD) · history · 설계 문서
```

## SEIREN에서 쓰기

```go
import (
	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/backend/onnx"
	"github.com/acurisdev/acused/source"
)

rules, _ := acused.LoadRules("configs/engine")
model, _ := onnx.NewSED(onnx.SEDConfig{ModelPath: "...", ClassMapPath: "...", LibraryPath: "..."})
defer onnx.Shutdown()                                   // 모든 모델을 닫은 뒤(defer는 거꾸로 돈다)
if c, ok := model.(io.Closer); ok { defer c.Close() }
src, _ := source.Device(source.DeviceConfig{Name: "XVF3800", Rate: 16000, Channels: 2})
res, err := acused.Run(ctx, acused.Options{
	Rules: rules, Features: acused.DefaultFeatures(), Source: src, Model: model,
	OnEvent: func(m acused.Message) {
		switch e := m.(type) {
		case acused.SeverityChange: // 종합 위험 등급 변화
		case acused.ClassEvent:     // 소리 종류별 상태 전이
		case acused.AsrResult:      // 음성 키워드
		_ = e
		}
	},
})
```

비공개 저장소라 SEIREN 쪽에서 `GOPRIVATE=github.com/acurisdev/*`와 SSH 별칭 매핑이 필요하다([platforms/rockchip/README.md](platforms/rockchip/README.md)). 같은 워크스페이스에서는 `go.work`로 바로 쓴다.

## 빌드 · 검증

```bash
# 게이트(CGO 없이): 모든 패키지
go build ./... && go vet ./... && go test ./...
# 전체 기능(ONNX·장치·ZMQ, CGO): ORT 라이브러리 필요
ORT_DYLIB_PATH=<libonnxruntime> go test -tags 'onnx live zmq' ./...
```

플랫폼 실행 파일은 각 플랫폼 환경에서 빌드한다(GD-096 — 크로스 툴체인을 만들지 않는다):

| 플랫폼 | 빌드 | 설명 |
|---|---|---|
| 맥 | `platforms/mac/build.sh` | [platforms/mac/README.md](platforms/mac/README.md) |
| Ambarella | Ubuntu + SDK `CC`로 `platforms/ambarella/build.sh` → `make_bundle.sh` | [platforms/ambarella/README.md](platforms/ambarella/README.md) |
| Rockchip | 예정 | [platforms/rockchip/README.md](platforms/rockchip/README.md) |

상위 SED 워크스페이스(`Acuris/SED/go.work`) 안에서는 그대로 빌드한다(워크스페이스가 이 모듈을 포함). `GOWORK=off`는 워크스페이스 밖에서 단독으로 빌드할 때만 필요하다(플랫폼 스크립트는 이미 붙인다).

## 핵심 계약

- **시간축**: 모든 timestamp는 `stream_ts`(스트림 시작 기준 초) 하나.
- **오디오**: 엔진 입력은 16 kHz mono float32 고정. 장치 형식은 입력(source) 경계에서 바꾼다. PCM은 RingBuffer로만 공유.
- **큐**: bounded + non-blocking + drop(`sed_score` DROP_OLD, `segment_cmd` DROP_NEW). 무기한 실행에서 메모리가 늘지 않는다(history 035).
- **메시지**: `type`/`schema_version`/`stream_ts` 공통, snake_case JSON.
- **종료**: 강제 종료 없음. `context` 취소로 graceful, 오류는 system event로.

## 문서

| 문서 | 내용 |
|---|---|
| [docs/handoff.md](docs/handoff.md) | **진입점** — 현재 상태·다음 할 일 |
| [CLAUDE.md](CLAUDE.md) | 작업 규칙·핵심 계약·환경 |
| [docs/decisions.md](docs/decisions.md) | 결정 로그(GD-xxx) |
| [docs/impl_history.md](docs/impl_history.md) | 작업 기록 인덱스(상세 `docs/history/NNN_*.md`) |
| [docs/python_dev_status.md](docs/python_dev_status.md) | Python이 실제로 구현한 것(정본) |
| [docs/test_plan.md](docs/test_plan.md) | 테스트·parity 전략 |
| [tools/golden/README.md](tools/golden/README.md) | 골든 fixture 생성 |
