# 011 — ASR 대기 구간 관측성 + Go 런타임 config 분리 (진단 + UX)

## 한 일

"ASR로 넘어간 뒤 바로 안 돌아오고 로깅이 대기 상태로 있는 느낌"이라는 체감을 **측정으로 분해**하고,
원인(설계상 대기 + 찍힐 이벤트 없음)에 맞춰 관측성을 보강했다. 그 과정에서 별개의 오해("Go가 음성을
과하게 인식한다")도 실측으로 규명했다. **파이프라인 계약·메시지 스키마·parity는 전부 불변**.

### 진단 (추측이 아니라 실측)

- **추론 비용은 무죄**: 2.5s 오디오 `Transcribe` = **6.1ms**(ComputeMel 5.1ms + ONNX 1.0ms,
  실시간 대비 0.0024x). SED/detect는 별개 goroutine이고 ASR의 sleep은 락을 잡지 않아 **블록 없음**.
- **진짜 원인 = 설계상 대기 + 콘솔 침묵**:
  1. ONSET → `COLLECTING`(DECAY/IDLE 신호 또는 `collect_timeout` 2.5s까지 대기) → `tail_margin` 0.5s
     sleep → 추론 → 결과. 이후 `cooldown` 1.0s 트리거 무시. **ONSET→asr 줄까지 최대 ~3s**.
  2. `class_event`는 **상태 전이 시에만** 발행되는데 발화 지속 중엔 Speech가 ACTIVE에 머물러 전이가 없다.
     per-frame `severity_status`는 GD-066에서 콘솔 제외했다 → **완전 침묵**.
- **부수 규명**: "음성 과다 인식"은 Go의 과민이 아니라 **config 차이**였다. Python은 `--event-config`
  없이 돌면 `human_speech`가 **아예 없는** 내장 프리셋(7 카테고리/29 클래스)을 쓴다. Go/Python이 같은
  YAML을 읽을 땐 **521 클래스 전 필드 완전 일치**(덤프 diff로 확인). FSM 게이트가 EMA가 아니라
  **raw의 peak-hold**(`signal = max(smoothed, peak_hold)`)인 것도 확인.
- **또 다른 실측 발견(별건, 미수정)**: 캡처 리샘플러 안티앨리어싱이 부실하다. `ResampleTaps` 기본 32라
  48k의 10kHz가 6kHz로 **-22dB**(torchaudio -45dB)로 되접힌다. Speech 점수엔 영향 없으나(0.92x)
  `Hiss` 1.48x·`White noise` 1.41x를 부풀린다. **파일 골든은 이 코드를 한 번도 통과하지 않는다**
  (16k 입력이면 `ident` 패스스루) → 무검증 상태. 후속 슬라이스 대상.

### 구현

- **`asr.StageParams.OnStatus`**(nil 허용): 상태 전이 시 `(state, segStart, segLatest)` 알림. `RunStage`가
  루프 상단에서 이전 상태와 비교해 전이할 때만 호출. 발행/parity 불변. `app.Options.OnAsrStatus`로 전달 →
  cmd가 `asr[COLLECTING] seg=[0.00,1.44]` 형태로 로깅. **OnEvent와 달리 직렬화되지 않음**(ASR goroutine
  직접 호출) → sink는 goroutine-safe여야 함(`log.Print` 사용, JSONL엔 미전송).
- **`--log-verbose`**(기본 off, `--log-events`와 조합): `FormatEventLine(m, verbose)`가 per-frame
  `severity_status`·`yamnet_scores`를 하트비트로 노출(들여쓰기로 전이와 구분). `sed_score`는 verbose에서도 제외.
- **`go_port/configs/event_detection.yaml`**: Python/src는 수정 금지 SSoT라 Go 런타임 config를 사본으로 분리.
  `human_speech` onset 0.35→0.60 / active 0.55→0.75(안전 마진). 나머지 516 클래스는 원본과 완전 동일.
- **진단 프로브 3종**(env 없으면 skip, 게이트 무해): `internal/audio/resample_probe_test.go`(48k→16k 덤프),
  `internal/detect/config_probe_test.go`(해석된 config 덤프), `internal/asr/latency_probe_test.go`(단계별 지연).

## 변경 파일

- **신규**: `go_port/configs/event_detection.yaml`, 진단 프로브 3종, `docs/history/011_asr_observability.md`(이 파일)
- **수정**: `internal/asr/stage.go`(OnStatus), `internal/app/pipeline.go`(OnAsrStatus), `internal/app/eventlog.go`
  (+`eventlog_test.go`: verbose), `cmd/acu-sed/main.go`·`cmd/acu-sed-smoke/main.go`(`--log-verbose` + asr status sink),
  `docs/decisions.md`(GD-067), `docs/impl_history.md`, `docs/handoff.md`
- Python/src/ **불변**.

## 검증

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...    # 전 패키지 green
CGO_ENABLED=1 go build -tags zmq|onnx|live|'onnx live zmq' ./...        # 4종 태그 빌드 불변
```

- **단위**: `FormatEventLine` verbose on/off(severity_status·yamnet_scores 노출/은닉, sed_score는 항상 은닉,
  빈 top_scores 방어) + 기존 전이 포맷 불변.
- **실기**(ORT + 실제 모델): `--log-events`로 ASR 진행이 보인다 —
  `asr[COLLECTING] → asr[PREPROCESSING] → asr[PROCESSING] → asr[IDLE] → asr "..."`.
  `--log-verbose`면 프레임마다 `scores Speech(0.987), …` 하트비트. **플래그 없으면 출력 1줄(종료 요약)로 종전과 동일.**
- **config**: 521 클래스 전 필드 덤프 diff → `human_speech` 5개만 변경, 나머지 516개 완전 동일.

## 결정 (GD 링크)

- [GD-067](../decisions.md#gd-067--asr-대기-구간-관측성--go-런타임-config-분리) — OnStatus 훅 · `--log-verbose` · Go config 분리.

## 알려진 한계

- **ASR 지연은 여전히 ~3s**(설계값). 더 빠르게 하려면 `collect_timeout`(2.5s)·`tail_margin`(0.5s)을 낮춰야
  하는데 짧은 발화가 잘릴 위험이 있어 이번엔 손대지 않았다.
- **`TriggerActive` 재진입 훅 미배선**: `stage.go`가 쓰지만 `pipeline.go`가 안 넘겨 항상 nil이다. 그 결과
  **길게 연속 발화하면 첫 ASR 결과 이후 추가 결과가 안 나온다**(말을 멈췄다 다시 시작해야 새 ONSET 전이 발생).
  Python도 `get_trigger_active=None`이면 동일 동작이라 버그가 아니라 **미배선 기능**(GD-051).
- **human_speech 문턱 조정은 실효가 거의 없다**(raw Speech 이봉분포). 안전 마진일 뿐, 발화 이벤트를 실제로
  줄이려면 카테고리 자체를 빼야 하는데 그러면 ASR 트리거가 사라진다.
- **리샘플러 앨리어싱 미수정**(위 진단 참조) — 별도 슬라이스.

## 다음 할 일

- **리샘플러 안티앨리어싱 수정**: `ResampleTaps` 32 → 64~128 + **리샘플러 parity 테스트 신설**(torchaudio 기준
  대조, 앨리어싱 억제량 검증). 현재 골든이 이 경로를 전혀 안 지나간다는 게 핵심 리스크.
- (선택) `TriggerActive` 배선 — 연속 발화 중 ASR 재진입.
- 본류는 GD-032 순서대로 크로스컴파일/배포 → RKNN fp16.
