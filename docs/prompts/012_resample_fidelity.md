# 012 — 캡처 적응 경로 정합 (FileSource resample + 안티앨리어싱 + parity 골든)

> 번호 주의: `docs/prompts/`는 010까지, `docs/history/`는 011까지 차 있어 한 칸 어긋나 있었다
> (011 관측성 작업은 프롬프트 파일 없이 진행됨). CLAUDE.md의 "프롬프트 번호 = history 번호"
> 불변식을 우선해 **011을 건너뛰고 012부터** 재정렬한다. 이후 슬라이스는 013~016.

아래 코드블록을 그대로 복사해 새 Claude Code 세션에 붙여넣는다.

````
# 작업: 캡처 적응 경로 정합 — FileSource resample 배선 + 안티앨리어싱 상향 + 리샘플러 parity 골든

## 오리엔테이션 (무엇을·왜)

PyToGo는 Python 실시간 SED 엔진 `acu_sed`(`Python/src/`, **수정 절대 금지 SSoT**)를
Go(`go_port/`, module `github.com/acuris/pytogo`)로 포팅하는 프로젝트다. Phase 1 CPU 기준선은
완성됐고(detect/sed/ONNX/ASR 골든 parity 전부 green), 지금은 **실기 튜닝 인프라 착수 직전**이다.

이 슬라이스는 `docs/Review_Improve.md` §2 **P0**을 구현한다. 배경(반드시 이해하고 시작):

1. **P1 튜닝 하네스(다음 슬라이스 012)가 현 코드로는 착수 즉시 막힌다.**
   시드 클립 `Python/src/sample_sound/`는 실측 **48kHz 2ch / 44.1kHz 2ch**인데,
   `NewFileSourceFromWAV`가 `sr != targetSampleRate`면 **에러를 반환**한다(GD-019).
   → 파일을 열 수조차 없다.

2. **같은 코드에 handoff가 "미해결 최우선 결함"으로 지목한 버그가 있다.**
   `ResampleTaps` 기본 32 → 48k의 10kHz가 6kHz로 **-22dB 누출**(torchaudio는 -45dB),
   `Hiss`/`White noise` 클래스 1.4배 부풀림.
   원인: 48000→16000은 gcd 약분으로 **L=1, M=3**이 되고, `designPolyphase`의 프로토타입 길이는
   `n = p*l = p` — 즉 **phase당 탭 수가 곧 총 필터 길이(32탭)**다. 48kHz에서 fc=8kHz인 32탭
   Kaiser LPF는 전이대역이 너무 넓어 스톱밴드가 뜬다.

3. **이 경로를 어떤 골든도 통과하지 않는다.** 라이브 캡처 전용이고, 기존 파일 골든은 전부
   16k 입력이라 리샘플러가 `ident` 패스스루로 빠져나간다.

세 사실이 한 곳으로 모인다: **FileSource에 적응 경로를 붙이면 (1)이 풀리고, 동시에 48k 파일
리플레이가 (3)을 해소하는 회귀 테스트가 된다.** 그 위에서 (2)를 고쳐야 P1 튜닝이 결함 섞인
스펙트럼 위에서 임계값을 잡는 사고를 피한다. 순서가 이래야 하는 이유가 이것이다.

## 먼저 읽을 파일

- `CLAUDE.md` — 절대 규칙, 검증 게이트, 작업 기록·커밋 규칙
- `docs/handoff.md` — 현재 상태(진입점). "⚠️ 미해결 결함" 단락이 이 작업 대상
- `docs/Review_Improve.md` §1.3 P0 · §2 P0 — 이 슬라이스의 정본
- `go_port/internal/audio/resample.go` — 폴리페이즈 FIR 리샘플러(전체)
- `go_port/internal/audio/capture.go` — `CaptureConfig` / `Adapter` / `captureCore`
- `go_port/internal/audio/source.go` — `FileSource`, `NewFileSourceFromWAV`, `ParseWAVMono`
- `docs/decisions.md` GD-019(supersede 대상) · GD-026(리샘플러 도입) · GD-009(parity 기준)
- `tools/golden/README.md` — 골든 생성기 관례(원본 import만, 출력 구조)

## 착수 전 계약 확인 (여기서 어긋나면 멈추고 사용자에게 확인)

- `Python/src/`는 **읽기 전용**. 골든 생성기는 `tools/` 아래에 둔다.
- 엔진 고정 포맷 16k mono float32(GD-005)는 불변. 적응은 **캡처 경계에서만**.
- **16k 입력 경로는 오늘과 바이트 동일해야 한다**(`ident` 패스스루 유지).
  기존 골든(detect·sed_onnx·sed_logmel·logmel·asr_*) 전부 green이 이것의 증명이다.
- 기본 빌드 CGO-free 유지. 이 작업은 `-tags live` 없이 전부 테스트 가능해야 한다
  (`Adapter`/`Resampler`는 이미 tag 무관 순수 Go).

## 구현

### (a) FileSource 적응 경로 배선

`NewFileSourceFromWAV`가 `sr != targetSampleRate`일 때 에러 대신 기존 `audio.Adapter`를
경유해 16k mono로 적응하게 한다.

- **`Adapter`는 이미 완성되어 있다**(downmix + 스트리밍 리샘플). 새로 만들지 말고 **배선만** 한다.
- `ParseWAVMono`가 이미 downmix까지 하므로, 파일 경로에서는 mono→resample만 필요하다.
  `Adapter`를 `Channels: 1`로 쓰거나 `Resampler`를 직접 쓰거나 — **둘 중 어느 쪽이 라이브
  경로와 코드를 더 많이 공유하는지**를 기준으로 고르고, 고른 이유를 주석에 남긴다.
  (목표는 "파일과 라이브가 같은 적응 코드를 탄다"이다. 경로가 갈리면 골든의 의미가 준다.)
- `sampleRate`/`DurationSeconds()`/`stream_ts`는 **적응 후 16k 기준**으로 일관되게.
  `stream_ts = 누적 출력 샘플수 / 16000`(결정적, wall-clock 미사용).
- 16k 입력은 리샘플러를 거치더라도 `ident` 경로라 **입력과 바이트 동일**해야 한다. 테스트로 잠글 것.
- `NewFileSource`(이미 적응된 샘플 직접 주입)의 시그니처·동작은 건드리지 않는다.

### (b) 안티앨리어싱 상향

- `ResampleTaps` 기본값 32를 상향한다. **값은 네가 실측해서 정한다** — 아래 (c)의
  스톱밴드 테스트를 먼저 쓰고, 목표 스펙을 만족하는 최소값을 고른다.
- 목표 스펙: **48k→16k에서 8kHz 이상 신호의 앨리어싱 누출 ≤ -45dB**(torchaudio 동급).
- 상향 후 연산량을 확인해 결과에 기록한다(리샘플은 16k 출력 기준 샘플당 p회 MAC이라
  실시간 대비 무시할 수준일 것으로 예상되나, **추정이 아니라 측정**으로 확인).
- `ResampleBeta`(Kaiser, 기본 8.6)도 탭 수와 함께 보고 필요하면 조정한다.

### (c) 리샘플러 parity 골든 — ★이 슬라이스의 핵심 산출물★

**중요 — 시간 낭비 방지**: torchaudio와 **샘플 단위 ±1e-4 일치는 달성 불가능**하다.
torchaudio `resample`은 `sinc_interp_hann` + `rolloff=0.99`이고 우리는 Kaiser windowed-sinc라
필터 설계 자체가 다르다. **"torchaudio 출력을 재현한다"를 목표로 삼지 말 것.**
대신 3층으로 잠근다:

1. **스톱밴드 테스트 (1차 게이트, 순수 Go, Python 의존 없음)**
   48k에서 8kHz 초과 순음(예: 9k/10k/12k/15kHz)을 넣고 16k 출력의 앨리어스 주파수 대역
   에너지를 측정 → **≤ -45dB** 단언. 결함을 직접 기술하는 테스트라 이게 진짜 게이트다.
   현재 코드(32탭)로 이 테스트가 **실패하는 것을 먼저 확인**한 뒤 (b)로 통과시킨다
   (= 회귀 테스트가 실제로 회귀를 잡는다는 증명).
   FFT는 `internal/logmel`의 기존 순수 Go FFT를 재사용할 수 있는지 먼저 확인한다.

2. **torchaudio 교차 검증 골든 (2차, 느슨한 허용오차)**
   `tools/golden/gen_resample_golden.py` 신설(`conda activate py310`, torch 2.9.1 +
   torchaudio 2.9.1 확인됨). 결정적 합성 입력(순음/스윕/화이트노이즈/음성 유사 신호)을
   48k·44.1k에서 16k로 변환한 출력을 `go_port/testdata/resample/`에 커밋.
   허용오차는 **샘플 단위 tight tolerance가 아니라** 대역별 에너지·상관계수 등
   **설계 차이에 둔감하고 gross error에는 민감한 지표**로 잡고, 고른 지표와 임계값의
   근거를 `testdata/resample/README` 또는 생성기 docstring에 남긴다.
   기존 골든 관례(`manifest.json` + 시나리오별 `config.json`/입력/기대값)를 따른다.

3. **패스스루 테스트**: 16k 입력 → 출력 바이트 동일(`ident`). 기존 골든 불변의 국소 증명.

### (d) 결정 기록

- **GD-019를 Superseded 처리**한다(조용히 수정 금지 — 요약표 상태 + 상세 본문 둘 다).
- 새 GD(다음 번호는 `docs/decisions.md` 확인, GD-067 다음)로 확정:
  파일 리플레이 적응 정책 / 탭 수와 그 근거 / **리샘플러 parity를 "torchaudio 샘플 재현"이
  아니라 "스톱밴드 스펙 + 느슨한 교차검증"으로 정의한 이유**.
  마지막 항목이 후임자가 가장 헷갈릴 지점이라 반드시 명문화한다.

## 검증 게이트

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```

- 기존 골든 **전부 green**(16k 경로 불변의 증명). 하나라도 깨지면 (a)에서 16k 패스스루가
  깨진 것이니 되돌린다.
- 신규 스톱밴드 테스트 green(그리고 32탭에서는 fail했음을 결과에 기록).
- 선택: `CGO_ENABLED=1 go build -tags onnx ./...`, `go build -tags live ./...` 빌드 확인.
- **실증**: `Python/src/sample_sound/scream_1.wav`(48k 2ch)가 실제로 리플레이되는지
  `cmd/acu-sed-smoke`로 확인하고 결과를 기록한다. 이게 P1 착수 가능의 실질 증명이다.

## 기록 (3종 필수)

1. `docs/history/012_resample_fidelity.md` 신규 생성 — 자기완결형:
   한 일 / 변경 파일 / 검증(게이트·테스트 결과·**측정한 스톱밴드 dB 수치 전후**) /
   결정(GD 링크) / 알려진 한계 / 다음 할 일(= P1 하네스 013).
   프롬프트 번호(012)와 history 번호(012)가 일치한다 — 상단 "번호 주의" 참조.
2. `docs/impl_history.md` — 인덱스/현황표 한 줄 + 링크만 갱신(본문 금지)
3. `docs/handoff.md` "현재 상태" 갱신 — **"⚠️ 미해결 결함(리샘플러)" 단락을 해소로 갱신**하고,
   "다음 할 일"에서 해당 항목을 P1 하네스로 교체

## 커밋 (슬라이스)

논리 슬라이스로 나눈다. 각 슬라이스는 그 자체로 `go build/vet/test` green:

- 슬라이스 1: 스톱밴드 테스트 + 골든 생성기·fixture (실패하는 테스트 먼저면 더 좋다)
- 슬라이스 2: 탭 상향 + FileSource 적응 배선
- 슬라이스 3: 문서(history/impl_history/handoff/decisions)

이 작업과 **무관한 미추적/기존 파일은 스테이징하지 않는다**(`.claude/settings.json` 등).
커밋 후 해시를 보고한다.

## 범위 밖 (하지 말 것)

- detect/sed/logmel/asr 코어 수정
- P1 하네스(`acu-sed-eval`) 구현 — 다음 슬라이스(013)다
- 임계값 튜닝 — 하네스 없이 손으로 만지지 않는다
- 실시간 캡처 경로의 구조 변경(탭 수 기본값 외)
````
