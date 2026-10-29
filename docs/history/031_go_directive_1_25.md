# 031 — go.mod 지시어 1.25.0 통일

> 실행: 2026-10-29. [GD-092](../decisions.md)(GD-004 대체), 루트 `Docs/decisions.md` SD-008. 프롬프트 파일 없이 대화에서 진행(SIREN 루트 총괄 세션).

## 한 일

1. `go_port/go.mod`의 `go` 지시어 `1.23` → `1.25.0`(`go mod edit -go=1.25.0`). `toolchain` 줄 없음, `go.sum` 변화 없음.
2. 같은 `go.work`의 `go-xvf3800`·`go-xvf3800/benchmark`도 같은 값으로 올림(그 repo에서 따로 커밋). `Motion_Sensor`는 이미 1.25.0.
3. 문서의 1.23 표기 갱신: `CLAUDE.md`, `README.md`, `docs/decisions.md`(GD-092 추가, GD-004 Superseded), `docs/impl_history.md`, `docs/handoff.md`.

## 이유

SIREN을 루트에서 통합 관리하기로 하면서 PyToGo가 통합 메인으로 `Motion_Sensor` 패키지(go 1.25.0)를 쓰게 된다. 그러면 최소 버전은 어차피 1.25로 오른다. 사용자 결정: 높은 버전 기준으로 통일.

## 변경 파일

`go_port/go.mod`, `CLAUDE.md`, `README.md`, `docs/decisions.md`, `docs/impl_history.md`, `docs/handoff.md`, `docs/history/031_go_directive_1_25.md`. 코드 변경 없음.

## 검증

Go 1.25.3 linux/arm64(`GOTOOLCHAIN=local`):
- `go build ./... && go vet ./... && go test ./...` green.
- `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...` green.
- 태그 빌드(`onnx`·`live`·`zmq`)는 이 환경에서 미검증 — macOS 개발 머신에서 한 번 확인 필요.

## 알려진 한계

1.25 미만 툴체인으로는 빌드 불가. 배포는 크로스 컴파일 바이너리라 타깃 런타임 영향 없음.

## 다음 할 일

handoff의 다음 할 일 그대로(032 and_gate detect 연결 등).
