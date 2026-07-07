# PyToGo — 핸드오프 (Handoff)

이 문서는 **계정/세션과 무관하게** 프로젝트를 이어받기 위한 단일 진입점이다. 새 Claude(또는 사람)는 이 문서 → [CLAUDE.md](../CLAUDE.md) → [impl_history.md](impl_history.md) → [decisions.md](decisions.md) 순으로 읽으면 전체 맥락이 복원된다.

> SSoT(Single Source of Truth)는 리포 안의 문서·코드다. 대화 기억에 의존하지 말 것. 각 작업 프롬프트는 콜드 스타트에서도 스스로 오리엔트되게 자기완결형으로 작성한다.

## 프로젝트 개요

Python 실시간 오디오 SED(Sound Event Detection) 엔진 `acu_sed`(`Python/src/`)를 **Go로 포팅**(`go_port/`, module `github.com/acuris/pytogo`). 문법 복제가 아니라 **계약·상태전이·부동소수 순서의 동등성** 유지 + Go 관용구(goroutine/channel/context) 최적화가 원칙.

**절대 규칙**: `Python/src/`는 참조 전용(SSoT), **절대 수정 금지**. 대용량 자산(onnx/rknn/npz/wav/rfft)은 리포 미추적(gitignore).

## 현재 상태 (2026-07-06 기준)

**Phase 1(M0~M7) 완료 + 후속 3건 완료.** 기본 빌드는 CGO-free, ONNX는 `-tags onnx`, 라이브 캡처는 `-tags live`.

| 영역 | 패키지 | 상태 |
|---|---|---|
| 런타임 코어 | `internal/rt` (큐/드롭·metrics·SystemBus·Wiring·Runner) | ✅ |
| 오디오 | `internal/audio` (RingBuffer·levels·FileSource·input·resample·LiveSource) | ✅ |
| 순수 로직 | `internal/detect` (EMA/FSM/aggregate + YAML + 스테이지) | ✅ 골든 12종 parity ±1e-4 |
| 메시지 | `internal/msg` (발행 7종) | ✅ |
| SED 루프 | `internal/sed` (루프 + DummyModel + Model 인터페이스) | ✅ |
| log-mel 프론트엔드 | `internal/logmel` (순수 Go, 안티앨리어싱 FFT) | ✅ Go fft vs Py fft 1.2e-6 |
| ONNX 백엔드 | `internal/sed/onnx` (waveform + logmel-onnx CNN, `-tags onnx`) | ✅ class_scores 비트~8.9e-7 |
| 러너 | `cmd/acu-sed-smoke` (FileSource/LiveSource → SED → detect → event) | ✅ end-to-end |

실환경 검증: 실제 wav + ORT 1.22로 Python 레퍼런스와 이벤트 시퀀스 parity OK(최대차 3.77e-6), RTF ~0.005. mac mic → logmel-onnx → CNN → detect 실동작 확인. 상세: [validation_phase1.md](validation_phase1.md).

## 검증 게이트 (변경 전/후 필수)

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # 기본(CGO-free) 전부 green
# 선택: CGO_ENABLED=1 go build -tags onnx ./...   (ORT 1.22 + ORT_DYLIB_PATH 필요)
#       go build -tags live ./... / -tags 'onnx live' ./...   (malgo/miniaudio, 실기)
```

parity 기준(GD-009): 상태전이 시퀀스·프레임 **정확 일치** + 수치 **±1e-4**. 골든은 `go_port/testdata/`(detect·sed_onnx·sed_logmel·logmel), 생성기는 `tools/`(Python **import만**, 원본 불변).

## 유예 / 다음 후속 (착수 전 사용자 확인)

- **RKNN FP16 백엔드** — 실배포 타깃(Rockchip NPU). 음성모델은 int8 정확도 붕괴 → **fp16**(int8 대비 ~20~30% 저하지만 정확). log-mel은 CPU 전처리(FFT가 NPU op 아님), CNN만 NPU fp16. **Rockchip 보드 + rknn SDK(aarch64/CGO) 필요**라 유예. `logmel-onnx`(CNN-only ONNX fp32) 백엔드가 이미 **parity 앵커** — RKNN 착수 시 CNN 세션만 교체해 대조.
- **LiveSource 하드닝** — 캡처 중 디바이스 분리(USB 언플러그)→AUDIO_ERROR 승격 + backoff reopen + 연속 초과 시 AUDIO_FATAL. (현재는 초기 open 실패만 retry.)
- **크로스컴파일/배포** — 타깃 Linux arm64(Rockchip): `GOOS/GOARCH` + 타깃 CC 크로스툴체인 + 타깃 `libonnxruntime`/miniaudio. `GOTOOLCHAIN=local` 오프라인.
- **Phase 2(신규 설계, 포팅 아님)** — Speech FSM·Segment Extractor·Supervisor·ZeroMQ·ASR. log-mel exact의 잔여 하드닝.

## 작업 방식 메모

- **프롬프트 작성**: VS Code Claude Code를 태스크마다 compact/clear하며 쓰므로, 각 구현 프롬프트는 콜드 스타트 전제 **자기완결형**(상단 오리엔테이션 + 읽을 파일 지목 + 규칙·게이트·기록·착수 전 계약 확인)으로, 복사 편하게 **단일 코드블록**으로 만든다.
- 새 결정은 `decisions.md`에 GD-xxx로 추가(현재 GD-026까지). 기존 결정 변경 시 조용히 고치지 말고 Superseded 처리.
- 각 마일스톤/작업 완료 시 `impl_history.md`에 한 일·검증·결정·다음을 기록.
- 착수 전 Python 원본을 읽어 계약을 이해하고, "동등해 보이는 새 구현"으로 대체하지 않는다.

## 결정 로그 요약

GD-001~026(전문 [decisions.md](decisions.md)). 핵심: GD-005(16k mono float32 고정)·GD-006(RingBuffer RWMutex)·GD-007(채널 backbone+context)·GD-009(parity 기준)·GD-011(waveform ONNX CPU 기준선)·GD-012(onnxruntime_go CGO, tag onnx)·GD-013(malgo, tag live)·GD-021(모델 경로 로딩·자산 sha256)·GD-024(log-mel pure-Go)·GD-025(logmel-onnx)·GD-026(캡처 적응·resample·stream_ts).
