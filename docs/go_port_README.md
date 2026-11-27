> **superseded (2026-11-27)** — `go_port/`는 저장소 루트로 옮겨졌다(GD-094). 현재 구조는 [../README.md](../README.md).

# go_port

`acu_sed`(Python) 실시간 SED/Event 엔진의 Go 포팅. 도메인 그룹형 패키지 구조.

- 원본은 참조 전용: `../Python/src/` (변경 금지)
- 현재 Python 실제 구현 현황: `../docs/python_dev_status.md`
- 작업 규칙/계약: `../CLAUDE.md`

## 구조 (도메인 기준)

    cmd/acu-sed-smoke/     최소 실행/스모크 러너
    internal/
      config/              Settings (런타임 설정값)
      msg/                 메시지 스키마/정규화
      rt/                  실시간 배관: 큐·드롭·메트릭·시스템이벤트·wiring·러너
      audio/               링버퍼 + 레벨 + 입력 소스
      sed/                 SED 루프 + Model 인터페이스
        onnx/              ONNX CPU 백엔드(sed.Model 구현)
      detect/              Event Detection 순수 로직 + 설정
    testdata/              parity fixture

의존 방향: config/msg ← rt ← audio/sed/detect ← cmd. (sed가 Model 인터페이스를 정의, onnx가 구현)

## 포팅 순서

1. 순수 로직: rt(큐/드롭) → audio(ringbuffer) → detect(FSM+config) → msg (단위 테스트)
2. 런타임: config + rt(wiring/러너) → sed 루프
3. 백엔드: sed/onnx (waveform ONNX CPU) — parity 기준선

parity golden 출력원: `../Python/src/scripts/smoke_phase4_event_detection.py`, `smoke_phase3_file_sed_onnx.py`
