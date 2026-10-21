# 026 — 브라우저 실시간 모니터 (`internal/web` + `acu-sed --web`)

> 실행: 2026-10-21. [GD-083](../decisions.md#gd-083--브라우저-실시간-모니터-internalweb--acu-sed---web). 신규 설계(Python 원본 없음). 프롬프트 파일 없이 대화에서 바로 진행(011과 같은 결번 성격 — `docs/prompts/026_*` 없음).
> 목적: Ambarella 기반 CCTV 보드에 엔진을 올려 **외부 브라우저에서 실시간 감지 결과를 보여 주는 데모**(타사 대표 대상). 화면 시안은 사용자 승인 후 구현.

## 한 일

엔진 출력을 브라우저로 보내는 웹 모니터를 붙였다. `acu-sed --web :8080`이면 내장 웹서버가 화면(/)과 실시간 스트림(/ws)을 제공하고, 같은 네트워크의 어떤 브라우저로도 `http://<기기IP>:8080`에 접속하면 된다. 엔진 동작·parity는 그대로다 — 기존 관측 경로(OnEvent·OnAsrStatus·Notifier)를 재사용하고, 음량만 SED 관측 훅을 하나 추가했다.

화면 구성(위→아래): 위험 등급(정상/주의/경고/긴급, 아이콘+글자) + 종합 점수 게이지(1.0/2.0/3.0 기준선) · 경고/긴급 배너 · 마이크 음량 60초 그래프(−55dB 감지 하한선) · 지금 들리는 소리(YAMNet 상위, 비명 AI 표시) · 음성 키워드(상태·신뢰도·후보·발화 듣기) · 위험 소리 램프 12종 · 이벤트 기록. 다크/라이트, 폰 폭 대응.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/sed/loop.go` | `Params.OnScore` 관측 훅(nil이면 불변) |
| `go_port/internal/app/pipeline.go` | `Options.OnSedScore` → sed 훅 전달 |
| `go_port/internal/web/messages.go` | 보조 메시지 4종(hello·audio_level·asr_status·segment) |
| `go_port/internal/web/hub.go` | 브라우저별 DROP_OLD 배포, 스냅샷(최근 음량 130·이벤트 200·최신 status/scores) |
| `go_port/internal/web/server.go` | `/`·`/ws`·`/segments/`·`/healthz`, graceful Shutdown, `SegmentNotifier` |
| `go_port/internal/web/static/index.html` | 내장 화면(시뮬레이션 모드 포함) |
| `go_port/cmd/acu-sed/main.go` | `--web`·`--web-name`·`--web-audio` 배선, 접속 주소 출력 |
| `go_port/go.mod`·`go.sum` | `github.com/coder/websocket` v1.8.12 |
| 테스트 | `web/hub_test.go`(5)·`web/server_test.go`(4)·`sed/loop_test.go`(+1)·`app/pipeline_test.go`(+1)·`cmd/acu-sed/main_test.go`(+3) |
| `docs/decisions.md` | GD-083 |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # green (internal/web 포함 전 패키지)
CGO_ENABLED=1 go build -tags onnx|live|zmq|'onnx live zmq' ./...                       # green
CGO_ENABLED=1 GOOS=linux GOARCH=arm64 CC="zig cc -target aarch64-linux-gnu.2.27" \
  go build -tags 'onnx live zmq' ./cmd/acu-sed                                         # green (보드용)
```

- 단위: DROP_OLD(읽지 않는 브라우저에 1024개 발행 → 블록 없음·최근 256개 유지·드롭 768 집계) · 스냅샷 순서/상한 · NORMAL 시 낡은 status 제거 · 엔진 JSON 무변형 · SegmentNotifier tee(오디오 URL은 켰을 때만) · `/` 의 `SIREN_SERVED=true` 치환 · `/segments/` 경로 차단(`../`, 형식 불일치) · WebSocket 왕복 + Shutdown 1001(<1초) · 포트 충돌=setup 오류 · `--web` 켜도 graceful exit 0 · OnScore가 발행값과 동일·detect 결과 불변.
- **실기(맥, ORT 1.22.2)**:
  - 파일 재생 + Node WebSocket 클라이언트: hello·audio_level 40·class_event 8·severity_change 4·segment 2(audio_url 포함)·asr_result 1 수신, 종료 시 1001.
  - **라이브 마이크 + Chrome**: 화면이 "실시간 연결"로 붙어 실제 음량(−58dB)·장치 이름·모델 표기 표시. 3분 동안 이벤트 56·ASR 20건, SIGTERM에 `done` 로그로 graceful 종료.
  - 대화+유리+비명 합성 파일(40초) 재생 후 접속: 스냅샷으로 기록 32건·음량 그래프·키워드 복원, 긴급 단계 전이 표시.
- 실데이터로 보고 고친 것: 0.00 막대 숨김(조용할 때 YAMNet이 알파벳 순 0 값으로 채움) · 빈 기록 안내 줄바꿈 · 테마 아이콘 · 기록을 stream_ts 순으로 끼우기 · 기록에서 YAMNet 곁가지(비명 중 "개"·"Howl") 제외.

## 결정

[GD-083](../decisions.md) — 패키지·의존성, 메시지 계약(엔진 JSON 불변 + 보조 4종), DROP_OLD·스냅샷, 데이터 출처, 오디오 제공 opt-in, 화면 연결 규칙(기기 페이지는 시뮬레이션으로 넘어가지 않음), 표시 정책, 한계.

## 알려진 한계

- **인증·TLS 없음**: 같은 LAN 데모 전제. 인터넷 너머 접속이면 토큰 + `wss`(또는 터널) 필요.
- **system_event 미표시**: Supervisor가 버스 유일 소비자(GD-041). 마이크 끊김 등을 화면에 띄우려면 Supervisor Snapshot 경로 설계가 필요.
- **파일 재생은 실시간보다 빠르다**: 화면 시각이 압축된다(리허설용으로는 라이브 마이크 권장). 실시간 속도 재생 옵션은 없음.
- **웹 폰트**: Google Fonts(IBM Plex Sans KR) — 오프라인이면 시스템 한글 폰트로 대체(레이아웃 유지).
- **보드 실행은 미확인**: arm64 바이너리 빌드까지만 확인. Ambarella 보드의 ORT(1.22 필요)·ALSA 설정은 보드에서 확인할 것.

## 다음 할 일

- Ambarella 보드에 바이너리·모델·설정 올려 `--web`으로 라이브 확인(ORT 경로·`arecord -l`·캡처 설정은 Python 때 쓰던 값 재사용).
- (데모 전 결정) 장치 이름·`--web-audio` 사용 여부·인터넷 노출 여부(→ 토큰/TLS).
- 기존 계획 이어서: positive 확충 → **027** and_gate detect 연결(원래 026으로 잡았던 것) → 020 FA/hour.
