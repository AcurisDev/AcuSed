# 009 — 실기 통합 스모크 (마이크 불필요 범위 실행·측정·기록)

## 성격

새 기능이 아니라 **실행·측정·기록**. [runbook_integration.md](../runbook_integration.md)의 사다리 중 **마이크가
필요 없는 단계(V0·V1·V2+parity·V5-file)**를 실제 바이너리로 빌드·실행해 CPU 기준선이 실기에서
동작함을 확인했다. 마이크 의존(V3·V4·V5-live·V6)은 사람 수동 실행이라 이번 범위 밖.

## 실행 환경 (프로브)

| 항목 | 값 |
|---|---|
| Go | go1.26.4 darwin/arm64 |
| OS | Darwin 25.5.0 (arm64, MacBook Pro) |
| C 컴파일러 | Apple clang 21.0.0 (CGO 가능) |
| ORT dylib | `…/py310/…/onnxruntime/capi/libonnxruntime.1.22.2.dylib` 존재(env로 주입) |
| conda py310 | 존재(레퍼런스 대조용) |
| ffmpeg | `/opt/homebrew/bin/ffmpeg` 존재(16k mono 변환) |
| 자산 | test_16k_smoke.wav·model_fixed_b1_15360.onnx·yamnet_class_map.csv·iitp_model.onnx(+labels)·event_detection.yaml·validate 스크립트 **전부 존재** |

→ 환경 부족으로 SKIP한 단계 없음(마이크 단계만 범위 밖).

## 단계별 결과

| 단계 | 상태 | 핵심 수치/로그 | 비고 |
|---|---|---|---|
| **V0 게이트** | ✅ PASS | `go build/vet ./...` ok, `gofmt -l` 무출력, `go test -race ./...` 전 패키지 ok | — |
| V0 태그 빌드 | ✅ PASS | `zmq`·`onnx`·`live`·`onnx live zmq` 전부 빌드 성공 | CGO(clang) + ORT |
| V0 ONNX 골든 | ✅ PASS | `-tags onnx` `./internal/sed/onnx/`·`./internal/asr/` ok | ORT_DYLIB_PATH 주입 |
| **V1 파일 dummy** | ✅ PASS | exit 0, `sed_score=12`·`yamnet_scores=12`(=max-windows), system_event 에러 0, `/tmp/v1.jsonl` 12줄 | test_16k_smoke.wav |
| **V2 파일+ONNX SED** | ✅ PASS | exit 0, scream_16k(3.3s): `class_event=7 severity_change=2 final=EMERGENCY`, 크래시 없음 | model_fixed_b1_15360 |
| **V2 Python parity** | ✅ PASS | `PARITY OK`: **max numeric diff 1.684e-07**(tol 1e-4), 14 non-yamnet 이벤트 + 5 yamnet 프레임 일치 | py310 레퍼런스 대조 |
| **V5-file ASR(dummy)** | ✅ PASS | exit 0, `asr_result=1` — human_speech 트리거 발생 → 스테이지 배관 OK | 0001_processed(2.5s) |
| **V5-file ASR(onnx)** | ✅ PASS | exit 0, `asr_result=1` — 실제 OnnxNemoAsrModel(mel→ONNX→top-K) 트리거·발행, 크래시 없음 | iitp_model.onnx |
| V3·V4·V5-live·V6 | ⏭ 범위 밖 | 마이크 의존 — 사람이 runbook으로 수동 | — |

## 관찰된 수치·해석

- **V1**: FileSource→RingBuffer→SED 루프→detect→event 배관과 bounded 종료·집계가 정상. dummy라 severity NORMAL.
- **V2**: scream_1을 16k mono(3.3s)로 변환 → ring 13s라 파일이 짧아 5 윈도우만 처리(정상, max-windows 24 미도달).
  실제 waveform ONNX가 비명을 EMERGENCY로 격상. **Go↔Python parity 1.68e-7**로 GD-009 기준(±1e-4)을 3자리 여유로 통과.
- **V5-file**: 녹음 음성(0001_processed) 2.5s가 detect에서 human_speech class_event를 내 **ASR가 실제로 트리거됨**.
  dummy·onnx 백엔드 둘 다 `asr_result=1` 발행 — SED ONNX 감지 → asr_trigger → mel → iitp_model 추론 → 라벨 발행까지
  end-to-end 무크래시. (top-1 라벨 텍스트는 smoke 러너가 asr_result를 `--out` sink로 라우팅하지 않아 요약 카운트로만
  관측 — 라벨 정확성은 008 골든에서 top1 인덱스·라벨 정확일치로 이미 검증.)

## 알려진 한계

- **마이크 단계 미실행**(V3·V4·V5-live·V6): 자동 실행 범위 밖. 실제 캡처 적응(48k/스테레오→16k mono)·graceful 종료·
  세그먼트 WAV 저장·라이브 ASR·ZeroMQ 알림은 runbook으로 사람이 수동 검증해야 함.
- **asr_result 텍스트 미노출**: `cmd/acu-sed-smoke`의 asr_consumer는 카운트만 하고 라벨 텍스트를 로그/`--out`으로
  내보내지 않는다 → 통합 스모크에선 발행 여부(카운트)만 확인. 필요 시 후속으로 asr_result를 OnEvent/로그에 라우팅 가능.
- **파일 소스 ASR 트리거 의존성**: ASR는 waveform SED가 그 음원을 human_speech로 분류해야만 트리거된다.
  0001_processed는 트리거됐으나, 일반적으로 파일 음원이 항상 트리거되진 않는다(runbook 노트대로 "미발생=파일 한계, 실패 아님").

## 다음 할 일

- **CPU 기준선 파일 기반 통합 스모크 PASS** — 크로스컴파일/배포(GD-032: Linux arm64 Rockchip) 착수 가능 상태.
- 마이크 단계(V3~V6)는 사람이 runbook으로 수동 검증(권한·디바이스·실측 튜닝).
- (선택) smoke 러너가 asr_result 라벨을 로그로 출력하도록 소폭 개선하면 V5 관측성 향상.
