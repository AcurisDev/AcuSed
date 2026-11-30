# 구현 히스토리 (Implementation History)

각 구현 페이즈(마일스톤)마다 **무엇을·어떻게 했고, 검증 결과·결정·다음 할 일**을 기록한다. 새 항목은 위(최신)로 추가한다.

- 마일스톤 정의: [go_porting_plan.md](go_porting_plan.md) §4 (M0~M7)
- 테스트 게이트: [test_plan.md](test_plan.md) §4
- 결정 로그: [decisions.md](decisions.md)
- 상태: ✅ 완료 / 🔨 진행중 / ⬜ 예정 / ⏸ 보류

## 진행 현황

| 마일스톤 | 대상 | 상태 | 완료일 |
|---|---|---|---|
| M0 | 스캐폴드 + 공용 타입 | ✅ (공용 타입은 M3 state.go에서 정의) | 2026-07-01 |
| 골든 파이프라인(detect) | tools/golden + testdata/detect | ✅ | 2026-07-01 |
| M1 | `rt` 큐/드롭 + metrics/event 골격 | ✅ | 2026-07-01 |
| M2 | `audio.RingBuffer` | ✅ | 2026-07-01 |
| M3 | `detect` (EMA/FSM + config/YAML) | ✅ | 2026-07-01 |
| M4 | `msg` + `sed` 루프 (+DummyModel) | ✅ | 2026-07-02 |
| M5 | `rt` wiring + context 종료 + FileSource | ✅ | 2026-07-02 |
| M6 | `sed/onnx` (ONNX CPU) | ✅ | 2026-07-02 |
| M7 | `cmd/acu-sed-smoke` 러너 (end-to-end) | ✅ | 2026-07-02 |
| 오디오 스파이크 | LiveSource(mac/Linux USB) 조기 검증 | ⏸ (GD-013 Pending, Phase 1 밖) | — |
| Phase 2: Speech FSM | `internal/speech` + `rt.RunTee` fan-out + `msg.SegmentCmd` | ✅ | 2026-07-06 |
| Phase 2: Segment Extractor + ZeroMQ | `internal/segment` + `audio` WAV writer + `-tags zmq` PUSH | ✅ | 2026-07-08 |
| Phase 2: Supervisor | `internal/rt` Supervisor(정책 엔진 + graceful shutdown, bus 단일 소비자) | ✅ | 2026-07-08 |
| Phase 2: 통합 러너 | `internal/app`(조립부 추출) + `cmd/acu-sed`(생산 entrypoint, 시그널·exit code) | ✅ | 2026-07-08 |
| ASR 골격(1/3) | `internal/asr`(포팅: 상태기계+DummyAsrModel+Identity) + detect 트리거 훅 + `--enable-asr` | ✅ | 2026-07-08 |
| ASR 전처리(2/3) | `internal/asr` `StandardPreprocessor`(preprocess_for_asr exact) + 골든 7종 parity ±1e-6 + 기본 배선 | ✅ | 2026-07-08 |
| ASR mel(3a/4) | `internal/asr` `ComputeMel`(_compute_mel_features torchaudio exact) + 자산 embed + 골든 6종 parity ±1e-3 | ✅ | 2026-07-08 |
| ASR ONNX(3b/4) | `internal/asr` `OnnxNemoAsrModel`(mel→ONNX→softmax→top-K 라벨, -tags onnx) + classify 순수 로직 + tag 팩토리·플래그 + 골든 4종 parity(top1 정확·probs ±1e-3) — **ASR end-to-end 완료** | ✅ | 2026-07-08 |
| 실기 통합 스모크 | 실행·측정·기록: 마이크 불필요 사다리(V0 게이트/태그빌드/골든 · V1 파일 dummy · V2 파일+ONNX+Python parity 1.68e-7 · V5-file ASR dummy·onnx 트리거) 전부 PASS | ✅ | 2026-07-08 |
| 러너 관측성 | `--log-events`(콘솔 실시간) + asr_result를 OnEvent/`--out`으로 라우팅 + OnEvent 직렬화 계약(race 수정) + 순수 포매터 `app.FormatEventLine` | ✅ | 2026-07-09 |
| ASR 관측성·config | ASR 상태 전이 콘솔 노출(`OnStatus`) + `--log-verbose` 하트비트 + Go 런타임 config 분리(`go_port/configs/`, human_speech 문턱 상향) | ✅ | 2026-07-13 |
| 캡처 적응 경로 정합(P0) | `FileSource` resample 배선(라이브와 동일 `Adapter`) + `ResampleTaps` 32→128 + 리샘플러 parity 골든 13종(torchaudio 교차검증) — **P1 튜닝 하네스 선행 해소** | ✅ | 2026-07-20 |
| 튜닝·회귀 하네스(P1) | `internal/eval`(순수 판정) + `cmd/acu-sed-eval`(evaluate/sweep/distribution) + 12클립 실측 기준선 — **P6 흡수, P5 착수 권고 근거 확보** | ✅ | 2026-07-20 |
| 상관 카테고리 그룹(P5) | `detect` `aggregate_groups`(mode max+secondary_weight / residual_max) — 비명 클립 aggregate **6.1~9.4→3.5~5.6** 마진 정상화, EMERGENCY 유지. 골든 12종 불변 | ✅ | 2026-07-20 |
| CCTV 보드 설치 묶음(033) | 개발보드 설치본·ORT·사운드 설정 보관(`ambarella/`, 미추적) + `run.sh`가 묶음 `lib/`의 ORT 사용·`dmic_gain` 없으면 알림·`setup-audio`(/etc/asound.conf 설치·게인 저장) + `tools/board/asound.conf` + `make_ambarella_bundle.sh`(크로스 빌드→`siren-<커밋>.tar.gz`, BUILD_INFO·MANIFEST.md5). 개발보드 별도 폴더에서 묶음 ORT로 기동 확인. [history/033](history/033_cctv_board_bundle.md) | ✅ (CCTV 보드 미시도) | 2026-11-04 |
| CCTV 보드 + ipnc 오디오 입력(034) | 제품 보드는 카메라 앱 ipnc가 마이크 독점(link·리샘플 끔 → dsnoop 실패, 원복) → ipnc 플러그인 포트 127.0.0.1:60001(G.711 µ-law 8k)을 읽는 `--source ipnc`(`internal/audio/ipnc.go`, 순수 Go) + `run.sh` 입력 자동 선택·포트 8090·방화벽·PATH. 보드 `/mnt/plugin/acuris/siren`에서 기동, 모니터 확인. 실사용 결과 8k는 인식률 크게 저하(특히 파열음) → CPRO에 플러그인 스트림 품질 상향 요청 방향. [history/034](history/034_cctv_ipnc_audio.md) | ✅ (CPRO 회신 대기) | 2026-11-04 |
| 무기한 실행 메모리 누수(035) | 파이프라인이 `Result` 개수를 세려고 모든 이벤트 메시지(yamnet_scores는 프레임마다)를 쌓아 CCTV 보드 RSS 80→300MB(시간당 약 100MB) → 개수만 세기(`eventTally`) + Supervisor 이벤트 최근 256개·CollectorNotifier 최근 1024개. 30분 실음원 비교 +48MB → 평평, 결과 동일. 회귀 테스트. [history/035](history/035_live_memory_leak.md) | ✅ | 2026-11-05 |
| AcuSed 재구성(036) | 이름 AcuSed·모듈 `github.com/milesgo/acused`(go.mod 루트), 공개 API `acused`(SEIREN import) + `source/`·`backend/onnx/`·`sink/`, 판정 규칙 `configs/engine/` 4파일, 플랫폼 `platforms/<mac|ambarella|rockchip>/`(main·config.yaml·빌드/실행·assets git 제외), 플래그 → 설정 파일. 맥 실음원 8분 결과 재구성 전과 동일. GitHub `Milesgo/AcuSed` 연결. [history/036](history/036_restructure_acused.md) | ✅ (보드 확인 대기) | 2026-11-27 |
| 폴더 이름 변경 뒤 정리(037) | 폴더 `PyToGo` → `AcuSed`(루트 SD-012, 루트 go.work 갱신) — `GOWORK=off` 안내를 워크스페이스 밖 단독 빌드용으로 정리(build.sh는 이유 주석), 문서·에이전트의 옛 `go_port/` 경로 정리, Rockchip 타깃을 루트 SD-011(CM3I → CM3J, XVF3800 I2S 입력·임계값 재보정 필요)로 갱신. 코드 동작 변경 없음. [history/037](history/037_rename_followup.md) | ✅ | 2026-11-27 |
| 패키지 매뉴얼(043) | `docs/cpro/run_manual.md` — 플러그인 패키지 만들기·서명·설치·업데이트·문제 해결·패키지 기록. 0.1.1 서명 확인(md5 `520aeee1…`, OK vendor 1001). 문서만. [history/043](history/043_run_manual.md) | ✅ | 2026-11-30 |
| 게인 단계(044) | `internal/audio/condition.go` — 게인 전 80 Hz 고역통과 + 게인 뒤 피크 리미터(-1 dBFS, 홀드 20 ms), 잡음 제거·AGC 기각. 플러그인 `gain 10`·`highpass_hz 80`·`limiter`, 0.1.2. 실측 조용할 때 -41 → -46 dBFS. [history/044](history/044_gain_stage.md) | ✅ | 2026-11-30 |
| 원음 듣기(042) | SDK가 준 PCM을 받은 그대로 웹 모니터 `/audio`(바이너리 WS, 헤더 32B + S16LE)로 — 화면 Play/Stop·형식/크기/레벨/빠짐 표시, `output.web.live_audio`(기본 끔), 브라우저별 DROP_OLD. `acused.RawChunk`·`RawTapper`(추가), compass `SetRawTap`. 패키지 0.1.1(시험용 켬, 설명 한 줄). SDK로 게인 조정 불가 확인. GD-101. [history/042](history/042_live_audio_monitor.md) | 🔨 (0.1.1 설치·확인 대기) | 2026-11-30 |
| CCTV 플러그인 패키지(041) | `acuris_sed` 0.1.0 — SDK `default_plugin` 틀 복사(`platforms/ambarella/plugin/`, 설치·부팅 스크립트 그대로, `startapp.sh`는 `--config`·8090 방화벽만) + `config-plugin.yaml`(compass, bin/ 기준 경로) + 로그 파일 `output.log_file`(5MB 회전) + `make_plugin.sh`(build → stage → tar → SDK `enc2_sign.sh` → `enc2_verify`, `NOSIGN=1`) + `build.sh -s -w`(9.0 MB). 실제 자산으로 **서명 패키지 생성·검증 OK**(`plugin-acuris_sed-V0.1.0-20261127.enc` 26 MB, OK vendor 1001) → **CCTV 제품 보드에 설치·running(사용자 확인)**. GD-100. [history/041](history/041_plugin_packaging.md) | ✅ (재부팅·장시간·품질 비교 남음) | 2026-11-27 |
| CPRO 플러그인 정리 문서(040) | `docs/cpro/2026-11-27-cpro-ambarella-plugin-guide.md` — 경과·개발 환경·Compass SDK 요점·AcuSed 구현(039)·**패키징 규칙**(설치·부팅 흐름, 복사 목록, 이름·버전·쓰기 위치, 서명·검증)·패키지 계획·남은 결정. 문서만. [history/040](history/040_cpro_plugin_guide_doc.md) | ✅ | 2026-11-27 |
| Compass 오디오 입력(039) | CPRO 플러그인 SDK v1.3.0(libcompass 1.3) 연동 1단계 — `platforms/ambarella/compass/`(cgo 한 바이너리 `-tags compass`, C 호출부만 얇게) `compass_audio` PCM 16 kHz 입력 + 순수 Go 청크 처리(seq 기준 무음 채움·generation 리셋·stall Err·REFUSED → 캡처 속도) + `audio.Capture` 공개 + 설정 `audio.compass` + `build.sh`(cv72 툴체인·rpath·glibc 2.34) + vendor 인증서 체인 검증. 가짜 client 시험 11개, cv72 gcc 크로스 빌드 OK. 기본값은 ipnc 유지. GD-099. [history/039](history/039_compass_audio_source.md) | 🔨 (보드 미검증) | 2026-11-27 |
| 저장소·모듈 경로 변경(038) | 원격 `Milesgo/AcuSed`(잘못 올림) → `AcurisDev/AcuSed`(SSH 별칭 `github.com-acurisdev`), 모듈 `github.com/milesgo/acused` → `github.com/acurisdev/acused`(Go 파일·go.mod 67개), 문서·GD-098(GD-094 (A) 일부 대체), 요약표 GD-093~097 누락 보충. 동작 변경 없음. [history/038](history/038_repo_module_path.md) | ✅ (push 대기) | 2026-11-27 |
| Ambarella 문서 정정(032) | handoff·README·인덱스의 낡은 Ambarella·타깃 서술 정정(데모 예정일 경과·결과 기록 없음, 크로스 빌드는 Ambarella에서 확보·RockChip 배포는 남음, ORT는 C API 22 이상) + 2026-11-04 사용자 확인("보드에서 잘 돈다", 보드 미접속) + **linux/arm64 크로스 빌드(zig) 절차를 repo에 기록** + `run_ambarella.sh` 주석 027→028. 코드·결정 변경 없음. [history/032](history/032_ambarella_docs_correction.md) | ✅ | 2026-11-04 |
| Go 지시어 통일(031) | `go_port/go.mod` `go 1.23` → `1.25.0`(GD-092, GD-004 대체) — SIREN 워크스페이스 Go 모듈 4개를 Motion_Sensor 기준에 맞춤. 코드 변경 없음. [history/031](history/031_go_directive_1_25.md) | ✅ | 2026-10-29 |
| 정규화·보드 오디오(030) | `internal/normalize`(`--normalize`, 소리 있을 때만 모델 입력 −20dBFS로) + 보드 캡처 48kHz·DMIC 210 고정·컨트롤 생성 + 보드 대 맥 총성 음향 분석(EQ 보정 안 함) + 데모용 `run.sh`(정리·믹서·백그라운드·웹 확인) — 총성 −10dB 긴급 25→47%. [history/030](history/030_board_audio_normalize.md) | ✅ | 2026-10-23 |
| 총성 강화(029) | `internal/impulse`(총성 모양 순간음 `--gun-impulse`) + `gunfire_event` 복합 사건 + composite `exclude_any`·`component_min_score`·`suppressed_by`, 총성의 차량 사고 오인 차단, 데모 화면 문구 고정 — 총성 긴급 51→60%, 헷갈리는 소리 오판 0. [history/029](history/029_gunshot_impulse.md) | ✅ | 2026-10-23 |
| Ambarella 보드 기동(028) | CV72(2×A76)에 설치(`/mnt/data/siren`, ORT=보드 venv 1.25.1), 캡처 백엔드·`--device`·`--mic-gain`(GD-086), DMIC Gain 189, 모니터 CPU 표시, `tools/board/run_ambarella.sh` — 보드 골든 PASS · CPU ~11%/1코어 · 74MB. [history/028](history/028_ambarella_board_bringup.md) | ✅ (자동 시작·장시간 미정) | 2026-10-21 |
| 보완 검출기 2종(027) | 사이렌 음높이 패턴 `internal/siren`(`--siren-dsp`) + 복합 사건 `internal/composite`(`composite_events:`·`--composite`, 차량 사고) — 학습 없이 수 초 패턴을 보는 모델 래퍼. 경보 인식 30~36%→51~52%, 사고 긴급 1%→10%, 주방·문 오탐 0%. [history/027](history/027_siren_crash_detectors.md) | ✅ (음악 오탐 미측정) | 2026-10-21 |
| 브라우저 실시간 모니터(026) | `internal/web`(허브·HTTP/WebSocket·내장 화면) + `acu-sed --web` + SED 관측 훅 `OnScore` — Ambarella CCTV 데모용. 엔진 JSON 불변 + 보조 메시지 4종, 브라우저별 DROP_OLD, 오디오 제공 opt-in. [history/026](history/026_web_monitor.md) | ✅ | 2026-10-21 |
| Scream 헤드 효과·검증(018~025) | YAMNet 임베딩 전이학습 헤드(binary v1/멀티라벨 v2) 배선(GD-076/077) + `compare` 하네스·관측성·레벨 게이트(GD-078~080) + **이벤트 층위 검증(GD-081)** + **AND 게이트 결합(GD-082)**: 헤드는 미탐 확실히 감소, 침묵-오탐은 게이트가 해결, **잔존 loud-speech 오탐은 and_gate(head≥onset AND yamnet_scream≥0.15)가 5/5·0/3으로 분리**. weighted 권고(021) 정정. [history/025](history/025_and_gate_combine.md) | 🔨 (측정·권고 완료, detect 연결·v3 대기) | 2026-08-20 |

> **Phase 1(M0~M7) 완료 (2026-07-02).** 런타임 코어(rt 큐/드롭·wiring·runner)·RingBuffer·SED 루프·Event Detection(+YAML)·메시지·waveform ONNX CPU 백엔드·end-to-end 스모크 러너까지 이식·검증 완료. 기본 빌드 CGO-free, ONNX는 `-tags onnx`. Python/src 무수정(SSoT).
> **Phase 2 진행(2026-07-06~08)**: LiveSource 하드닝(GD-027/028)·Speech FSM(GD-029~031)·Segment Extractor+ZeroMQ(GD-033~037)·Supervisor(GD-038~042)·통합 러너(GD-043~047)·ASR 골격 1/3(GD-048~052)·ASR 전처리 2/3(GD-053~055)·ASR mel 3a/4(GD-056~060)·**ASR ONNX 3b/4(GD-061~065)** 완료 → **ASR end-to-end 완비**. 타깃 순서 GD-032(CPU 먼저→RKNN 후속).
> **개선 로드맵 착수(2026-07-20~)**: [Review_Improve.md](Review_Improve.md)의 P0~P6. **P0(캡처 적응)·P1(튜닝 하네스, P6 흡수)·P5(상관 그룹)·P2+P3(speech/asr YAML 외부화) 완료 + 016 품질 슬라이스(speech 미탐·ASR 재트리거) 완료.** 남은 것은 P4 class_defaults(**조건부** — 전역 defaults가 이미 있어 실제 중복 실측 후 판단)와 014가 남긴 튜닝(scream_2 민감도·loud_unknown weight).
> **다음/유예**: RockChip 보드 배포(크로스 빌드는 Ambarella에서 확보 — [history/032](history/032_ambarella_docs_correction.md)) → RKNN fp16 NPU(logmel-onnx 앵커) / stage 재시작(GD-039)·AUDIO_ERROR escalation(GD-040)·주기적 상태 출력(GD-047) / log-mel exact.

---

## 2026-11-30 — 게인 단계: 고역통과 + 피크 리미터 (044)

- **요약**: 카메라 웹·SDK 모두 마이크 게인이 없어 소프트웨어 게인만 남음. 게인이 새로 더하는 손해만 막는다 — 게인 전 2차 80 Hz 고역통과(바닥 잡음의 47%가 80 Hz 아래, 모델은 125 Hz부터), 게인 뒤 하드 클리핑 대신 피크 리미터. 잡음 제거는 이벤트를 지워서 안 함(GD-102). 플러그인 0.1.2 = `gain 10`·`highpass_hz 80`·`limiter true`.
- **상태**: ✅(보드 확인 대기) · **상세**: [history/044_gain_stage.md](history/044_gain_stage.md)

## 2026-11-30 — 플러그인 패키지 매뉴얼 (043)

- **요약**: 패키지를 만들고 카메라에 올리는 절차를 `docs/cpro/run_manual.md` 한 장으로(준비물·자산 md5·바꿀 곳·make_plugin 단계별 출력·서명·설치·업데이트 주의·문제 해결·버전 기록). 사용자가 0.1.1을 서명했고 검증 OK.
- **상태**: ✅ · **상세**: [history/043_run_manual.md](history/043_run_manual.md)

## 2026-11-30 — 원음 듣기: SDK 오디오를 8090에서 Play/Stop (042)

- **요약**: "게인 부족" → SDK에는 게인 조정 API가 없음을 확인(카메라 웹 설정·`audio.gain`만). 들어오는 품질·크기를 보려고 SDK 청크를 **받은 그대로**(게인·변환 전) 웹 모니터 별도 WebSocket `/audio`로 보내고 화면에 Play/Stop과 형식·청크 크기·kbps·빠짐·원음 레벨을 표시. 기본 꺼짐(개인정보), 시험 패키지 0.1.1에서만 켬. 공개 API에 `RawChunk`·`RawTapper` 추가(SEIREN 영향 없음).
- **상태**: 🔨 · **상세**: [history/042_live_audio_monitor.md](history/042_live_audio_monitor.md)

## 2026-11-27 — CCTV 카메라 플러그인 패키지(.enc): acuris_sed (041)

- **요약**: 사용자 결정(이름 `acuris_sed`·0.1.0·8090 켬)대로 패키징을 구현. SDK `default_plugin`을 `platforms/ambarella/plugin/`에 복사해 펌웨어가 부르는 스크립트는 그대로 두고 `plugin.conf`·`info.dat`·`pluginlang.json`·`startapp.sh`(두 곳)만 고침. 앱이 `output.log_file`로 로그를 직접 쓰게 해(5MB 회전) `startapp.sh`를 원본에 가깝게 유지. `make_plugin.sh`가 빌드부터 서명·검증까지. 가짜 자산으로 서명 전 `.bin` 구성 확인, 실제 서명(passphrase)·카메라 설치는 남음.
- **상태**: 🔨 · **상세**: [history/041_plugin_packaging.md](history/041_plugin_packaging.md)

## 2026-11-27 — CPRO Ambarella 플러그인 정리 문서 (040)

- **요약**: 지금까지의 CPRO Ambarella 작업을 한 문서로 — 목표(펌웨어가 아니라 플러그인 `.enc`), ipnc 8k → Compass SDK 경과, WSL 빌드 머신 폴더 지도, Compass 서비스·규칙, cgo 구현과 입력 계약, 펌웨어가 정한 패키징 규칙(설치 복사 목록·자동 시작 조건·startapp·서명/검증)과 AcuSed 패키지 구성안, 남은 결정. 코드 변경 없음.
- **상태**: ✅ · **상세**: [history/040_cpro_plugin_guide_doc.md](history/040_cpro_plugin_guide_doc.md) · 문서 [docs/cpro/2026-11-27-cpro-ambarella-plugin-guide.md](cpro/2026-11-27-cpro-ambarella-plugin-guide.md)

## 2026-11-27 — CPRO 플러그인 SDK(Compass) 연동 1: compass_audio 입력 (039)

- **요약**: CPRO 플러그인 SDK v1.3.0의 `compass_audio`(마이크 PCM 8/16/48k, 100 ms 청크)가 034의 품질 상향 요청을 충족 → `platforms/ambarella/compass/`에 cgo 한 바이너리로 연결(GD-099). C 호출은 `client_cgo.go`뿐, 청크 처리·재시도 규칙은 순수 Go로 가짜 client 시험. `audio.source: compass`(16000·mix), `build.sh`가 cv72 툴체인으로 `libcompass.so.1`을 링크(rpath `$ORIGIN/lib:$ORIGIN/assets/lib:$ORIGIN/../lib`). vendor 인증서(ID 1001) 체인 검증 OK. 기본 게이트·race·arm64 태그 vet green. 보드 미검증 — 기본값은 ipnc 유지.
- **상태**: 🔨 (보드 확인·출력·패키징 남음) · **상세**: [history/039_compass_audio_source.md](history/039_compass_audio_source.md)

## 2026-11-27 — 저장소·모듈 경로 변경: AcurisDev/AcuSed (038)

- **요약**: 잘못 올린 원격 `Milesgo/AcuSed` 대신 앞으로 쓸 `AcurisDev/AcuSed`로 origin 변경, 모듈 경로를 `github.com/acurisdev/acused`로(SEIREN이 아직 없어 바깥 import 없음 — 지금이 비용 최소). 문서(CLAUDE.md·README·플랫폼 README·handoff)와 GD-098. 기본·태그 게이트 green, 맥 빌드 정상.
- **상태**: ✅ (push 대기) · **상세**: [history/038_repo_module_path.md](history/038_repo_module_path.md)

## 2026-11-27 — 폴더 이름 변경(PyToGo → AcuSed) 뒤 정리 + 루트 SD-011 반영 (037)

- **요약**: 저장소 폴더가 `Acuris/SED/AcuSed`로 바뀌고 루트 총괄이 `go.work`·`.gitignore`·에이전트를 고쳤다(루트 SD-012). 이제 워크스페이스 안에서는 `GOWORK=off` 없이 빌드 — 안내를 정리하고 플랫폼 build.sh에는 이유 주석. 036 재구성 뒤 남은 `go_port/` 경로(골든 문서·에이전트·파이프라인 개요·handoff 링크) 정리, runbook에 재구성 이전 형식 주의. handoff·Rockchip README에 SD-011(개발보드 CM3I → 양산 CM3J, NPU FP16 사용자 확인·수치 미검증, XVF3800 I2S + SPI, 임계값 재보정 미착수). 코드 동작 변경 없음.
- **상태**: ✅ · **상세**: [history/037_rename_followup.md](history/037_rename_followup.md)

## 2026-11-27 — AcuSed 재구성: 공통 엔진 + 플랫폼별 폴더 (036)

- **요약**: PyToGo → AcuSed. go.mod를 루트로(모듈 `github.com/milesgo/acused`), SEIREN이 import하는 공개 API `acused`, 입력·공통 ONNX 백엔드·출력 패키지, 판정 규칙 4파일, 플랫폼별 폴더(맥·Ambarella, Rockchip 자리)와 설정 파일 실행. 동작 동일(맥 실음원 비교). [GD-094~097](decisions.md).
- **상태**: ✅ (CCTV 보드 확인 대기) · **상세**: [history/036_restructure_acused.md](history/036_restructure_acused.md)

## 2026-11-05 — 무기한 실행 메모리 누수 수정 (035)

- **요약**: CCTV 보드에서 엔진 RSS가 몇 시간 만에 80MB → 300MB 가까이. 원인은 큐가 아니라 결과 집계용 목록 — 파이프라인이 모든 이벤트 메시지를, Supervisor가 모든 시스템 이벤트를, 기본 notifier가 모든 구간 알림을 보관. 개수만 세고 목록은 최근 N개로. 실음원 30분 비교 +48MB → 평평(결과 동일), 보드 교체 후 72~76MB 유지(사용자 확인).
- **상태**: ✅ · **상세**: [history/035_live_memory_leak.md](history/035_live_memory_leak.md)

## 2026-11-04 — CCTV 제품 보드 설치 + ipnc 오디오 입력 (034)

- **요약**: 제품 보드는 ipnc가 마이크를 독점 → dsnoop 공유 실험 실패(snd_pcm_link 미지원, 원복) → ipnc 플러그인 오디오 포트(60001, G.711 µ-law 8k)를 읽는 `--source ipnc` 추가, `run.sh`가 자동 선택. 보드에서 기동·모니터 확인. [GD-093](decisions.md).
- **후반**: 실사용에서 8k 입력은 개발보드(48k→16k)보다 인식률이 크게 떨어짐(특히 파열음). 사용자 결정 — 드라이버·믹싱 공유는 하지 않고 CPRO에 플러그인 오디오 스트림 품질 상향(16k 이상·무압축 PCM16) 요청.
- **상태**: ✅ (CPRO 회신 대기) · **상세**: [history/034_cctv_ipnc_audio.md](history/034_cctv_ipnc_audio.md)

## 2026-11-04 — CCTV 보드용 설치 묶음 (033)

- **상태**: ✅ (CCTV 보드 자체는 미시도) · **상세**: [history/033_cctv_board_bundle.md](history/033_cctv_board_bundle.md)
- **한 줄**: 같은 보드를 쓰는 실제 CCTV 보드 설치 준비 — 개발보드가 빌려 쓰던 ORT(venv 1.25.1)와 CPRO `/etc/asound.conf`를 묶음에 넣고, `run.sh`가 묶음 ORT를 쓰며 `setup-audio`로 오디오 설정을 설치하게 했다. `make_ambarella_bundle.sh`로 커밋이 찍힌 tar.gz 생성.
- **결정**: 없음(GD-092까지 그대로).
- **검증**: 개발보드 별도 폴더에 풀어 MANIFEST OK·setup-audio·기동·웹 200·엔진이 묶음 ORT를 불러온 것 확인 후 정리.

## 2026-11-04 — Ambarella 관련 문서 정정 + arm64 크로스 빌드 절차 (032)

- **상태**: ✅ · **상세**: [history/032_ambarella_docs_correction.md](history/032_ambarella_docs_correction.md)
- **한 줄**: 현재 상태 문서(handoff·README·이 인덱스)의 Ambarella·타깃 서술을 사실에 맞추고, 미추적 `acu-run.sh`에만 있던 linux/arm64 전체 기능 크로스 빌드(zig) 절차를 repo에 남겼다. 2026-11-04 사용자 확인 "현재 암바렐라 개발보드에서는 잘 돈다"(이번 작업은 보드 미접속). 데모(예정 2026-10-26)는 결과 기록 없음. 지난 히스토리 본문은 두고 정정표로 기록.
- **결정**: 없음(GD-092까지 그대로).
- **검증**: 게이트 변경 전후 green. 크로스 빌드 명령을 맥(Go 1.27.3·zig 0.17.0)에서 실행 — aarch64 ELF, 최대 `GLIBC_2.17` 요구. 보드 실행은 안 함.

## 2026-10-29 — go.mod 지시어 1.25.0 통일 (031)

- **상태**: ✅ · **상세**: [history/031_go_directive_1_25.md](history/031_go_directive_1_25.md)
- **한 줄**: SIREN 루트 통합 관리 착수에 맞춰 `go 1.23` → `1.25.0`. 코드 변경 없음.
- **결정**: [GD-092](decisions.md)(GD-004 대체), 루트 SD-008.
- **검증**: Go 1.25.3 linux/arm64에서 build/vet/test green, `GOOS=linux GOARCH=amd64 CGO_ENABLED=0` 빌드 green.

## 2026-10-23 — 조건부 정규화 + 보드 오디오 기준선 + 데모용 run.sh (030)

- **상태**: ✅ · **상세**: [history/030_board_audio_normalize.md](history/030_board_audio_normalize.md)
- **한 줄**: 작은 소리를 모델이 못 알아듣는 문제를 입력 게인이 아니라 **조건부 정규화**로(모델 사본만, 소리 있을 때만) → 보드 DMIC 210 고정·48kHz 캡처 → 보드 총성 원음 분석(고음 −4~7dB, 상승 19.5ms — 음향 경로, 보정 안 함) → 데모는 `./run.sh` 하나로.
- **결정**: [GD-090](decisions.md)·[GD-091](decisions.md)(GD-087 (C) 대체).
- **검증**: 정규화 커밋 시점 게이트 green, 보드 run.sh 연속 재시작·ssh 종료 후 유지·믹서 복원 확인, 보드에서 정규화 끔/켬 비교(켬 우세).

## 2026-10-23 — 총성 강화 (029)

- **상태**: ✅ · **상세**: [history/029_gunshot_impulse.md](history/029_gunshot_impulse.md)
- **한 줄**: 027 플레이북 그대로 — 총성 녹음(작게·크게)·헷갈리는 소리 녹음 → 순간음 특징 분석(상승 1.0 vs 13ms) → 순간음 검출기 + 총성 복합 사건 → 반복 측정(총 라벨 0.3, 사건 우선순위, 유리 제외) → 보드 반영.
- **결정**: [GD-088](decisions.md)·[GD-089](decisions.md).
- **검증**: 기본 게이트·태그 green, seed 12/12·speech 6/6 불변, 실녹음 엔진 실측(총성 긴급 51→60%, 오판 0).

## 2026-10-21 — Ambarella CV72 보드 기동 (028)

- **상태**: ✅ (부팅 자동 시작·장시간 안정성 미정) · **상세**: [history/028_ambarella_board_bringup.md](history/028_ambarella_board_bringup.md)
- **한 줄**: `ssh Ambarella`(192.168.0.100)에 엔진 설치·실동작. PulseAudio 때문에 ALSA 게인을 건너뛰던 입력(−71dB)을 `--capture-backend alsa`로 해결, 출고 DMIC 게인(237)이 과해 189로 조정, 모니터에 CPU·메모리 표시.
- **결정**: [GD-086](decisions.md)(캡처 백엔드·`--device` 결함 수정·소프트 게인)·[GD-087](decisions.md)(배포 기준선).
- **검증**: 보드에서 골든 테스트 detect 37·logmel 8·audio 80·asr 68 PASS, 전 기능 CPU ~11%/1코어·74MB.

## 2026-10-21 — 학습 없는 보완 검출기 2종: 사이렌 패턴 + 복합 사건 (027)

- **상태**: ✅ (음악 오탐 미측정) · **상세**: [history/027_siren_crash_detectors.md](history/027_siren_crash_detectors.md)
- **한 줄**: YAMNet 0.96초 조각이 놓치는 수 초 패턴을 모델 래퍼로 보완. ①사이렌: 음높이 궤적 4패턴 → `__siren_dsp__`. ②복합 사건: 차량+유리/충격/파편 성분을 3.84초에서 묶어 `__vehicle_crash__`(가중치 3.0). 둘 다 플래그 opt-in, 끄면 기존과 동일.
- **결정**: [GD-084](decisions.md)·[GD-085](decisions.md).
- **검증**: 기본 게이트 green + 태그·arm64 + seed 12/12·speech 6/6 불변 + 실녹음 4건(경보 2·사고·헷갈리는 소리) 실측.

---

## 2026-10-21 — 브라우저 실시간 모니터 (026)

- **상태**: ✅ · **상세**: [history/026_web_monitor.md](history/026_web_monitor.md)
- **한 줄**: `acu-sed --web :8080`이면 내장 웹서버가 화면(/)과 WebSocket(/ws)을 제공해 같은 네트워크의 브라우저로 실시간 감지 결과(위험 등급·음량·지금 들리는 소리·음성 키워드·위험 램프·이벤트 기록)를 본다. Ambarella CCTV 보드 데모용. 순수 Go라 기본 빌드에도 포함.
- **결정**: [GD-083](decisions.md) — 엔진 JSON 불변 + 보조 메시지 4종, 브라우저별 DROP_OLD·스냅샷, 음량은 SED 관측 훅, 발화 WAV는 `--web-audio`로만, 기기 페이지는 끊겨도 시뮬레이션으로 넘어가지 않음.
- **검증**: 기본 게이트 green + 태그 4종 + arm64 크로스 빌드 + 실기(맥 라이브 마이크 + Chrome "실시간 연결", 파일 재생 + 스냅샷 복원).

---

## 2026-08-20 — AND 게이트 결합 + 네거 확충 (025)

- **상태**: ✅ · **상세**: [history/025_and_gate_combine.md](history/025_and_gate_combine.md)
- **한 줄**: 024가 밝힌 loud-speech 오탐을 어떤 결합이 막는지 `compare`에서 positive/negative 양쪽으로 측정. `and_gate`(`head≥0.824 AND yamnet_scream≥0.15`) + `--yamnet-thr`/`--and-head-thr`/`--yamnet-sweep`. 네거 `neg_fight_1/2/3` 추가. detect 코어·config·기준선 불변(측정·권고, detect 미연결).
- **결정**: [GD-082](decisions.md) — and_gate 도입(측정 전용)·021 weighted 권고 정정.
- **★실측★**: **and_gate만 5/5·0/3**(augment 3/3 오탐, weighted 3/5·gate 1/5로 진짜 비명 사망). 평탄 구간 [0.06, 0.30], 안전 마진 6.6배. **약점**: recall이 YAMNet 비명 민감도에 종속. 다음: positive 확충 → 026 detect 연결.

---

## 2026-08-20 — 레벨 게이트 이벤트 층위 검증 (024)

- **상태**: ✅ · **상세**: [history/024_gate_event_verification.md](history/024_gate_event_verification.md)
- **한 줄**: 023의 프레임 근사 결론을 evaluate(detect FSM 전체)로 검증. 네거 매니페스트 `negative_clips.yaml` 신규(오탐 회귀 감시). 코드 변경 없음.
- **결정**: [GD-081](decisions.md) — 네거 매니페스트 + 이벤트 층위 검증 + 023 정정.
- **★실측★**: sample_4(싸우는 목소리) head OFF PASS / **head ON FAIL** — 침묵 FA는 게이트가 전부 차단했지만, **큰 소리 격앙 말소리 1프레임(head 0.952)**이 onset을 넘어 실제 `human_scream_shout` 오탐 이벤트. 023의 "잔존=한숨" 지목은 타임라인 40행 절단 탓이라 정정.

---

## 2026-08-20 — 레벨 게이트로 헤드 침묵-오탐 차단 측정 (023)

- **상태**: ✅ · **상세**: [history/023_level_gate_effect.md](history/023_level_gate_effect.md)
- **한 줄**: 022가 밝힌 침묵-오탐을 detect 레벨 게이트(-55dB, 이미 구현)가 막는지 compare에서 실측. `--level-gate`/`--gate-sweep`(기본 off·산식 불변).
- **결정**: [GD-080](decisions.md) — 레벨 게이트 관측(프레임 근사·측정 전용) + **우선순위 재조정**.
- **검증**: 기존 compare/timeline 단위 green(산식 불변) + 신규 5종.
- **★실측★**: augment **fa 26.9%→4.5%**(제거분 전부 -72~-84dB 깊은 침묵), recall 93.2%→88.6%(소폭). 잔존 4.5%=큰 소리 한숨/신음(게이트 무관). **결론: 침묵 오탐은 weighted/재학습이 아니라 이미 있는 레벨 게이트로 해결 → augment 유지가 단순·고recall. v3는 한숨/신음에 집중**.

---

## 2026-08-20 — compare 관측성: 프레임 타임라인 + YAMNet top-K (022)

- **상태**: ✅ · **상세**: [history/022_compare_observability.md](history/022_compare_observability.md)
- **한 줄**: compare에 `--timeline`(프레임 궤적)·`--show-top`(YAMNet top-K) 추가. **산식 불변**(021 판정 재사용, 기본 off).
- **결정**: [GD-079](decisions.md) — 타임라인/top-K 관측(기본 off·산식 불변·클립 GT flag).
- **검증**: 기존 compare 단위 green(산식 불변) + 신규 6종.
- **★관측이 021 해석 교정★**: sample_4 헤드 오탐 18프레임이 **전부 YAMNet Silence**(실제 발화선 헤드 옳게 낮음). "격앙 말소리 혼동"은 클립-max 아티팩트였고 **실제 오탐원은 침묵·한숨/신음**. weighted-veto 전제(YAMNet=0) 확정, 오탐 최장 3.4s 연속(latch로 못 지움). v3 하드 네거 최우선 = 침묵.

---

## 2026-08-20 — 헤드 효과 측정 하네스 compare + 멀티라벨 계약 (021)

- **상태**: ✅ · **상세**: [history/021_head_effect_harness.md](history/021_head_effect_harness.md)
- **한 줄**: 019 severity 델타(대리지표) 대신 **프레임 레벨 미탐/오탐**을 직접 재는 `acu-sed-eval compare`(결합 4종 augment/replace/gate/weighted·2×2 혼동표·네거 자동수집). 멀티라벨 헤드(6클래스) 계약 도입(eval 전용, binary·런타임 불변).
- **결정**: [GD-078](decisions.md) — compare 설계·클립 GT proxy·결합 4종·멀티라벨 계약·binary backup 복원.
- **검증**: 기본 게이트 green + 019 binary 12/12(멀티라벨이 binary 안 깸) + compare 단위 8종.
- **★실측(방향성)★**: 헤드는 **미탐 확실히 감소**(YAMNet 놓친 32프레임 회복·손실 0). **오탐은 augment(019)면 늘지만**(싸움 fa 27%), **weighted 결합이 YAMNet-veto로 완화**(recall 84% @ fa 1%). 019 augment(max)가 구조적으로 못 하던 것.

---

## 2026-08-12 — Scream 헤드 detect 연결 + 하네스 실측 (019)

- **상태**: ✅ · **상세**: [history/019_scream_head_detect.md](history/019_scream_head_detect.md)
- **한 줄**: 018이 만든 `__scream_head__`를 `human_scream_shout`에 **추가 클래스**로 연결(카테고리 내부 MAX, 사용자 결정 augment). head off→on 12클립 중 **2건만** 변화 — **scream_2 ATTENTION→WARNING**(YAMNet이 놓친 비명을 헤드가 0.989로 잡아 **014 민감도 손실 회복**), scream_4 final EMERGENCY→WARNING(max EMERGENCY 유지). non-scream 6클립 불변.
- **결정**: [GD-077](decisions.md) — augment(신호 교체 아님)·§3 임계값(시작점)·기준선 2개(head-off 불변 + head-on 신규).
- **검증**: 기본 게이트 green(detect 골든 불변) + head-off 12/12(클래스 무해) + head-on 12/12.
- **★한계★**: FA 감소는 시드셋에 YAMNet 오탐-비명이 없어 **미측정**(020 연속오디오 관문). §3 임계값 미확정.

---

## 2026-08-12 — Scream 헤드(전이학습) 통합: 배선 + parity (018, 스코어 생성까지)

- **상태**: ✅ · **상세**: [history/018_scream_head.md](history/018_scream_head.md)
- **한 줄**: 외부 팀이 YAMNet 1024-d 임베딩(`output_1`) 위에 얕은 MLP를 전이학습한 `scream_head_v1`을 배선. YAMNet 521-class는 **불변**, `output_1`→헤드→`sigmoid`를 **`__scream_head__` 2차 합성 클래스**로 class_scores에 가산 주입(`__loud_unknown__`과 동일 패턴). opt-in, 미지정 시 바이트 동일 → sed_onnx 골든 불변.
- **결정**: [GD-076](decisions.md) — 통합 전략(분류기 불변)·임베딩 크기 식별·**2단 parity 방어**(헤드 회귀 골든 + sha256 feature-parity 가드)·자산 정책(onnx 미추적/텍스트 계약 커밋).
- **검증**: 기본 게이트 green(head off = 오늘과 동일) + 헤드 parity max|Δlogit| **6.6e-7**(<1e-3) + 실증(scream 0.98~0.99 / explosion 0.06) + sha256 가드가 다른 YAMNet 투입 시 실제 에러.
- **범위**: 스코어 **생성**까지. detect 연결·FSM·임계 튜닝은 **019**, 연속오디오 FA/hour(배포 관문)는 **020**.

---

## 2026-07-22 — 실기 발화 onset 미탐 진단 (임계값 변경 없음)

- **상태**: ✅ · **상세**: [history/017_speech_onset_calibration.md](history/017_speech_onset_calibration.md)
- **한 줄**: 사용자 보고 미탐을 실측으로 가렸다. **세 가설(임계값 과상향·레벨 게이트·모델 한계) 전부 반증** — missed 클립의 Speech raw가 **p50 0.9952**(onset 0.60), rms **p50 -38.4dB**(게이트 -55)로 여유가 크고, **미탐 자체가 재현되지 않았다**(missed 4종이 control과 구분 없이 정상 점화). 규율대로 **임계값을 하나도 바꾸지 않았다**.
- **★부수 발견**: 실기 녹음이 `WAVE_FORMAT_EXTENSIBLE`+**int32 PCM**이라 파서가 **아예 읽지 못했다**(진단 착수 즉시 차단). SubFormat GUID 환원 + int32 디코딩 추가 — bits만 보고 float32로 처리하면 **조용히 오독**하는 함정이라 전용 테스트로 고정.
- **★역효과 실측**: onset 0.60→0.45만 해도 사용자 ambient 녹음이 human_speech 오탐(배경음 Speech p95 0.63) → GD-067의 0.60은 이 환경에서 정당(Supersede 안 함).
- **②라이브 진단(같은 슬라이스)**: `--capture-dump`(GD-074)로 엔진이 실제로 받은 소리를 떠 33.7초 실기 녹음 분석 → **캡처 경로도 정상**(라이브 Speech p50 0.9794 = 파일과 동일, rms -40.9dB). **진짜 원인은 미탐이 아니라 이벤트 입자 크기**: 33초 동안 Speech 이벤트가 2개뿐(첫 윈도우에서 ONSET 후 32초간 전이 없음) — 말 사이 쉼(1.5~3.4초)이 latch(4.8초)보다 짧아 "계속 말하는 중"으로 잡힌다.
- **부수 수정 2건**: [GD-074](decisions.md) ORT 종료 abort(세션·환경 미정리로 정상 완료인데 exit code가 SIGABRT였다) · [GD-075](decisions.md) **ASR 재진입 전진 가드**(016이 살린 재진입이 링 전진량을 안 봐 동일 구간을 16회 중복 인식 → **17건→2건**). 016 수정 자체는 실기에서 검증됨(`'출혈이야'` 인식).
- **결정**: [GD-073](decisions.md)·[GD-074](decisions.md)·[GD-075](decisions.md)

---

## 2026-07-22 — speech 경로 품질 결함 2종 (weak_cut 튜닝 + ASR 재트리거)

- **상태**: ✅ · **상세**: [history/016_speech_quality.md](history/016_speech_quality.md)
- **한 줄**: 도구가 완비된 뒤의 **첫 품질 슬라이스**. ①015가 0으로 잠가둔 `speech_weak_cut`(detect는 잡는데 FSM은 못 자름)을 **`ema_alpha` 0.25→0.35**로 해소 — 근본 원인은 임계값이 아니라 **EMA가 짧은 발화 안에서 enter까지 못 올라오는 것**이었다(2차원 그리드 18조합 + 시드 12클립 오탐 검사 근거). ②`TriggerActive` 배선으로 **연속 발화 재트리거 갭**(GD-051) 해소 — asr_results 1→≥2.
- **★설계 판단**: `candidate_hold` 2→1로도 ①이 풀리지만 **지속성 요구를 없애는** 것이라 미채택. ②는 단일 bool이 아닌 **라벨별 집합**으로 추적(Python `is_category_active` 대응 — 단일 bool이면 같은 카테고리 다른 라벨의 IDLE이 활성을 거짓으로 끈다).
- **결정**: [GD-072](decisions.md) — 튜닝 근거·탐색 방법(sweep 도구 대신 1회성 2차원 스크립트)·배선 위치·검증 3층.

---

## 2026-07-22 — Speech/ASR 설정 YAML 외부화 + 발화 기준선 (P2+P3)

- **상태**: ✅ · **상세**: [history/015_runtime_yaml.md](history/015_runtime_yaml.md)
- **한 줄**: speech·asr를 재빌드 없이 튜닝할 수 있게 운영 YAML로 외부화(로더는 **소비자 패키지** — 공용 `internal/config`는 순환이라 불가능)하고, 음성 경로가 회귀 스위트에 하나도 없던 공백을 **발화 기준선 5클립**으로 메웠다. 동작 불변은 동등성 DeepEqual + **기존 12클립 max_agg 소수점까지 동일**로 증명.
- **★실측 발견**: detect가 발화로 잡는 **10건 중 1건**을 Speech FSM이 못 자른다 — detect는 `max(EMA, peak_hold)` vs 0.60, FSM은 **EMA만** vs 0.35 + `candidate_hold` 2스텝이라, 약한 발화는 CANDIDATE→IDLE로 되돌아간다. P2의 "이원화"가 실제 **미탐**을 만든다는 증거 → 기준선 `speech_weak_cut`에 0으로 고정(고친 게 아니라 잠근 것).
- **결정**: [GD-071](decisions.md) — 로더 배치(순환 회피)·zero-value 정책(키 존재 검사)·**P2 재정의**·기준선 자산 정책.

---

## 2026-07-20 — 상관 카테고리 그룹 (P5: aggregate SUM 인플레이션 완화)

- **상태**: ✅ · **상세**: [history/014_aggregate_groups.md](history/014_aggregate_groups.md)
- **한 줄**: **detect 코어를 건드리는 첫 슬라이스.** `aggregate_groups`(Go 확장)로 한 사건이 상관 카테고리 여럿을 동시 점화해 생기는 SUM 인플레이션을 제어 — 비명 클립 max_agg **6.1~9.4 → 3.5~5.6**으로 마진 정상화하면서 EMERGENCY 도달은 유지. **그룹 미선언 시 기존과 비트 동일**(골든 12종이 증명).
- **결정**: [GD-070](decisions.md) — 스키마·비트 동일 보장 방식·soft_policy 처리·`secondary_weight` 근거·**`loud_unknown` 판단**.
- **두 가지 발견(둘 다 실측이 가설을 뒤집었다)**: ①**순수 MAX는 과교정** — scream_3이 EMERGENCY→WARNING으로 떨어졌다. 동반 증거에 0점을 주면 §1.2의 "동반 증거를 **요구**한다"를 반대로 어긴다 → `secondary_weight` 0.25(스윕으로 결정). ②**`loud_unknown`은 latch 아티팩트가 아니라 대수적 항등식** — `1 − maxKnown`이라 알려진 클래스와의 raw 합이 **정확히 1.0000**이다. 동시 점화는 독립 증거가 아니라 이중 계상 → `residual_max`.
- **검증**: 기본 게이트 green + 태그 3종 + detect 골든 12종 불변 + 신규 단위 11종(soft_policy 상호작용 포함) + 12클립 전후 비교표 + scream_3 궤적(EMERGENCY 도달 1.92s→2.40s로 한 홉 지연 = 동반 증거 요구가 작동).
- **민감도 손실(기록)**: scream_2 WARNING→ATTENTION. 이전 WARNING은 잔차 이중 계상 덕이라 정당한 탐지가 아니었다 — 임계값 튜닝 슬라이스로 이관.

---

## 2026-07-20 — 리플레이 기반 튜닝·회귀 하네스 `acu-sed-eval` (P1 + P6 흡수)

- **상태**: ✅ · **상세**: [history/013_eval_harness.md](history/013_eval_harness.md)
- **한 줄**: 임계값 튜닝을 "마이크 재실행 반복"에서 **"클립 + 기대치 선언 + 자동 평가"**로 전환. `internal/eval`(순수 판정, tag·모델·클립 없이 테스트) + `cmd/acu-sed-eval` 3모드(evaluate/sweep/distribution)로, `app.Run`을 재사용하는 **순수 오프라인 소비자**다(detect 코어·실시간 경로 무수정). 12클립 실측을 **행동 회귀 기준선**으로 고정(재실행 PASS 12/0/0).
- **결정**: [GD-069](decisions.md) — 기준선을 **"추측한 도메인 기대"가 아니라 "실측 후 고정"**으로 정의(FAIL 시 엔진/기대치 중 무엇이 틀렸는지 구분 가능하게) · 분포 수집은 `yamnet_scores`(상위 8개)가 아니라 **모델 데코레이터로 전체 class_scores**(저점수 클래스 유실 방지) · **P5(016) 착수 권고**.
- **검증**: 기본 게이트 green + 태그 3종 빌드 + 단위 20종(tag·모델·클립 불필요) + **결정성 3회 반복 바이트 동일**(궤적 포함) + 실증(12클립 평가·스윕·521클래스 전수 분포).
- **P5 실측(016 착수 근거)**: EMERGENCY 임계 3.0인데 `scream_3`은 **비명 1건이 상관 3카테고리 동시 점화로 agg 8.12**(1.9초 만에 EMERGENCY 관통), `scream_5`는 6카테고리 동시로 **9.37**. 설계 의도("단독 2.8 < 3.0이라 동반 증거 요구")가 SUM으로 우회되고 있다.

---

## 2026-07-20 — 캡처 적응 경로 정합 (P0: FileSource resample + 안티앨리어싱 + parity 골든)

- **상태**: ✅ · **상세**: [history/012_resample_fidelity.md](history/012_resample_fidelity.md)
- **한 줄**: 한 코드에 모여 있던 세 결함을 함께 해소 — ①`NewFileSourceFromWAV`가 sr≠16k를 에러로 막아 **시드 클립(44.1k/48k/24k 스테레오)을 열 수조차 없던 것**을 라이브와 **동일한 `audio.Adapter`** 경유로 적응, ②`ResampleTaps` 32→**128**(10kHz 앨리어싱 -21.9→-119.9dB, 덤으로 **7kHz 통과대역 -2.5dB 감쇠라는 미문서화 결함**도 -0.02%로 해소, 비용 RTF 0.003), ③**어떤 골든도 지나지 않던 경로**에 parity 골든 13종 신설. 16k 입력은 바이트 동일 패스스루라 기존 골든 전부 불변.
- **결정**: [GD-068](decisions.md)(적응 정책·탭 수 근거·**리샘플러 parity의 정의**) / [GD-019](decisions.md) **Superseded**.
- **검증**: 기본 게이트 green(기존 골든 전 항목 통과 = 16k 경로 불변 증명) + 신규 스톱밴드 테스트는 **32탭에서 fail·128탭에서 pass**(회귀 감지력 증명, `TestLegacy32TapsFailsSpec`으로 고정) + 실증: `sample_sound/` **12개 클립 전부** 리플레이 성공(변경 전 `scream_1.wav`는 에러 종료).
- **주의(후임자)**: 리샘플러 parity는 **"torchaudio 샘플 재현"이 아니다** — 독립 구현(Kaiser 폴리페이즈 vs Hann sinc 보간)이라 샘플 일치는 원리적으로 불가능. 절대 스톱밴드 스펙 + 느슨한 교차검증으로 정의했다. 지표 설계 함정 3종(잡음 바닥 가드·처프 부적합·원파형 상관 부적합)은 history 참조.

---

## 2026-07-13 — ASR 대기 구간 관측성 + Go 런타임 config 분리 (진단 + UX)

- **상태**: ✅ · **상세**: [history/011_asr_observability.md](history/011_asr_observability.md)
- **한 줄**: "ASR 후 로깅이 멈춘 느낌"을 실측 분해 — **추론은 6.1ms로 무죄**, 원인은 ①설계상 대기(`collect_timeout` 2.5s + `tail_margin` 0.5s + `cooldown` 1.0s)와 ②발화 지속 중엔 class_event 전이가 없어 콘솔이 침묵하는 것. `asr.StageParams.OnStatus` 훅으로 ASR 상태 전이(COLLECTING→PREPROCESSING→PROCESSING→IDLE)를 콘솔에 노출하고, `--log-verbose`로 per-frame 하트비트 추가. 곁들여 "Go가 음성을 과하게 인식한다"는 **config 차이**임을 규명(Python은 `--event-config` 없으면 human_speech가 없는 내장 프리셋; 같은 YAML이면 521 클래스 전 필드 일치). Go 런타임 config를 `go_port/configs/`로 분리(Python/src 수정 금지).
- **결정**: [GD-067](decisions.md)(OnStatus·`--log-verbose`·Go config 분리).
- **검증**: 기본 게이트 green + 태그 4종 불변 + 포매터 verbose 단위 + 실기(ASR 진행 4단계 콘솔 출력 확인, 플래그 없으면 출력 종전과 동일) + config 521 클래스 diff(human_speech 5개만 변경).
- **미해결(기록)**: 캡처 리샘플러 **안티앨리어싱 부실**(48k 10kHz → 6kHz로 -22dB 누출, torchaudio는 -45dB). **파일 골든이 이 경로를 전혀 안 지나감**(16k면 `ident` 패스스루) → 후속 슬라이스에서 탭 상향 + parity 테스트 신설.

---

## 2026-07-09 — 러너 관측성: `--log-events` + asr_result 라우팅 (UX 개선, 파이프라인 계약 불변)

- **상태**: ✅ · **상세**: [history/010_log_events.md](history/010_log_events.md)
- **한 줄**: 러너가 실행 중 침묵하던 문제와 [009](history/009_integration_smoke.md)의 "asr_result 미노출" 한계를 해소. ①`asr_consumer`가 `collectEvent`를 호출해 asr_result가 `--out` JSONL·콘솔로 흐르게(카운트 1회 유지, 기존 집계 불변), ②그 과정에서 발견한 **OnEvent 동시 호출 race**를 `collectEvent`의 mutex 내부 호출로 직렬화하고 계약 문서화, ③`--log-events`(기본 off, `--out`과 병용, class_event·severity_change·asr_result만) + 순수 포매터 `app.FormatEventLine`(tag-free, 두 러너 공용).
- **결정**: [GD-066](decisions.md)(라우팅·직렬화 계약·플래그·포매터). GD-047(주기적 상태 출력)은 별개로 유예 유지.
- **검증**: 기본 게이트 green + 태그 4종 빌드 불변 + 포매터 단위 + 라우팅 테스트(-race, sink 무락 집계 == 요약 카운트) + 실기(`--log-events`로 SED 이벤트·실제 ASR 라벨 실시간 출력, `--out`에 asr_result 포함, 플래그 없으면 출력 종전과 동일).

---

## 2026-07-08 — 실기 통합 스모크 (실행·측정·기록, 마이크 불필요 범위)

- **상태**: ✅ · **상세**: [history/009_integration_smoke.md](history/009_integration_smoke.md)
- **한 줄**: runbook 사다리 중 마이크 불필요 단계를 실제 바이너리로 실행·측정. **V0**(게이트 + `zmq/onnx/live/onnx live zmq` 태그 빌드 + ONNX 골든) · **V1**(파일 dummy, sed_score=12 exit 0) · **V2**(파일+ONNX SED, scream→EMERGENCY + **Python parity 1.684e-7** ≪ ±1e-4) · **V5-file**(ASR dummy·onnx 둘 다 human_speech 트리거 발생 → asr_result 발행, end-to-end 무크래시) 전부 PASS. 마이크 단계(V3~V6)는 범위 밖(수동). 환경: Go1.26·clang·ORT1.22.2·py310·ffmpeg 전부 존재.
- **결정**: 신규 GD 없음(실행·측정 작업). parity 기준 GD-009 재확인.
- **검증**: 위 표가 검증 자체. 코드·문서 변경 없음(문서 기록만). Python/src 불변(음원/모델 읽기·오프라인 16k 변환만, 출력은 /tmp).

---

## 2026-07-08 — ASR (3b/4, 마지막) OnnxNemoAsrModel exact 포팅 (포팅)

- **상태**: ✅ · **상세**: [history/008_asr_onnx_nemo.md](history/008_asr_onnx_nemo.md)
- **한 줄**: `asr_model.OnnxNemoAsrModel`(+`_softmax`)을 exact 이식해 **ASR end-to-end 완성**. 순수 로직(softmax/top-K/라벨/텍스트)은 `internal/asr/classify.go`(tag-free, -race)로, ONNX 세션은 `nemo.go`(`//go:build onnx`)로 분리 — `ComputeMel`(007)→`GetInputOutputInfo`+DataType로 발견한 `processed_signal`[1,64,T]·`processed_signal_length`[1] int64→`NewDynamicAdvancedSession` run→`logits`[1,501]→classify→`msg.AsrResult`. `app.NewAsrModel` tag 팩토리 + cmd `--asr-backend/--asr-model/--asr-labels`. 착수 전 `onnx.load` 실측으로 I/O·501 클래스 확정 후 사용자 승인.
- **결정**: [GD-061](decisions.md)(순수 로직·tie-break)·[GD-062](decisions.md)(I/O 발견·dynamic shape)·[GD-063](decisions.md)(config·sidecar 라벨)·[GD-064](decisions.md)(tag 팩토리·env 협조)·[GD-065](decisions.md)(골든·tolerance).
- **검증**: 기본 게이트(`build/vet/gofmt/test -race`) 전 패키지 green + `-tags onnx` 빌드/`-tags live/zmq/'onnx live'` 불변 + tag onnx 골든 4종 통과(top1 인덱스·라벨 정확일치, probs 1.3e-6·logits 2e-4·confidence 1.3e-6 ≪ ±1e-3). 모델/ORT 없으면 skip. 상세는 history 008.

---

## 2026-07-08 — ASR (3a/4) mel feature exact 포팅 (포팅)

- **상태**: ✅ · **상세**: [history/007_asr_mel.md](history/007_asr_mel.md)
- **한 줄**: `asr_model._compute_mel_features`(torchaudio 경로)를 순수 Go **`ComputeMel`**(`internal/asr`)로 exact 이식 — pre-emphasis→center reflect pad(256)→hann(320) offset 96→rfft512→power→slaney mel(257×64)→log(+2⁻²⁴)→per-freq z-score→feats[1,64,T]. 착수 전 실측으로 기준=torchaudio(librosa 미설치)·윈도우 offset 96·≤256 error 확정. hann·filterbank는 torchaudio 추출 커밋 자산(sha256 PROVENANCE), 512 FFT는 asr 자체 포함. 골든 6종(torchaudio) ±1e-3(실 신호 ~1e-5, silence 노이즈플로어 4.5e-4). 런타임 배선 변경 없음(008이 소비).
- **결정**: [GD-056](decisions.md)(기준=torchaudio)·[GD-057](decisions.md)(자산·FFT)·[GD-058](decisions.md)(파이프라인·tolerance)·[GD-059](decisions.md)(시그니처·≤256 error)·[GD-060](decisions.md)(골든·silence).
- **검증**: 기본 게이트(`build/vet/gofmt/test -race`) 전 패키지 green + `-tags zmq/live/onnx` 불변 + 골든 6종·자산 sha256 통과. 상세는 history 007.

---

## 2026-07-08 — ASR (2/3) 전처리 exact 포팅 (포팅)

- **상태**: ✅ · **상세**: [history/006_asr_preprocess.md](history/006_asr_preprocess.md)
- **한 줄**: `asr_preprocess.preprocess_for_asr`를 **`StandardPreprocessor`**(`internal/asr`)로 exact 1:1 이식 — `copy→noiseGate?→trimSilence?→normalizePeak?`, RMS/dBFS는 float64·PCM은 float32(FFT 없음). Python import만으로 골든 7 시나리오(`testdata/asr_preprocess/`, PCM=base64 float32 LE) 생성·대조(샘플 ±1e-6·길이 정확일치). app/러너 기본 Preprocessor를 Identity→Standard로 교체(Identity는 테스트/폴백 유지), PreprocessConfig zero면 DefaultPreprocessConfig 폴백.
- **결정**: [GD-053](decisions.md)(exact 포팅)·[GD-054](decisions.md)(골든 생성·검증)·[GD-055](decisions.md)(배선).
- **검증**: 기본 게이트(`build/vet/gofmt/test -race`) 전 패키지 green + `-tags zmq/live/onnx` 불변 + 골든 7종 통과. 상세는 history 006.

---

## 2026-07-08 — ASR (1/3) orchestration 골격 (포팅)

- **상태**: ✅ · **상세**: [history/005_asr_skeleton.md](history/005_asr_skeleton.md)
- **한 줄**: asr_thread를 포팅해 **`internal/asr`** 신설 — 순수 `Machine`(IDLE/COLLECTING/PREPROCESSING/PROCESSING, monotonic 시계 주입) + `RunStage`(구간 읽기·전처리·추론·발행). detect가 human_speech class_event를 `asr_trigger`로 가산 forward(event_output 불변), ASR 스테이지가 RingBuffer 구간→DummyAsrModel→`asr_result` 발행. 전처리=Identity(006 유예), OnnxNemoAsrModel(007 유예). app `--enable-asr`(기본 off).
- **결정**: [GD-048](decisions.md)(인터페이스·경계)·[GD-049](decisions.md)(detect 트리거 훅)·[GD-050](decisions.md)(구간 경계)·[GD-051](decisions.md)(상태기계·lastAsrEnd)·[GD-052](decisions.md)(발행·배선).
- **검증**: 기본 게이트(`build/vet/gofmt/test -race`, asr/app `-count=3`) + `-tags zmq/live/onnx` 불변 + detect 골든 회귀 없음 + 실 바이너리 `--enable-asr` graceful. 상세는 history 005.

---

## 2026-07-08 — Phase 2: 통합 러너 / 생산 entrypoint `cmd/acu-sed` (신규 설계, 포팅 아님)

- **상태**: ✅ · **상세**: [history/004_integrated_runner.md](history/004_integrated_runner.md)
- **한 줄**: 전 스테이지 배선을 `cmd/acu-sed-smoke`의 `runPipeline`에서 재사용 패키지 **`internal/app`**(`Run(ctx, Options) Result`, bounded/unbounded 파라미터화 + backend/source/notifier tag 팩토리 co-locate)로 추출하고, 그 위에 상시 구동 생산 entrypoint **`cmd/acu-sed`**(unbounded 기본, `signal.NotifyContext(SIGINT/SIGTERM)` graceful shutdown, 치명→exit 1/정상→0/setup→2)를 얹었다. smoke는 얇은 호출자로 축소(동작·테스트 불변).
- **결정**: [GD-043](decisions.md)(조립부 internal/app)·[GD-044](decisions.md)(exit code)·[GD-045](decisions.md)(notifier tag 격리)·[GD-046](decisions.md)(unbounded 플래그)·[GD-047](decisions.md)(종료 3소스 단일 cancel).
- **검증**: 기본 게이트(`build/vet/gofmt/test -race`, app/cmd `-count=3` 무플레이크) + `-tags zmq/live/onnx` 빌드 불변 + 실 바이너리 graceful exit 0. 조립부 테스트 이전 후에도 회귀 없음. 상세는 history 004.

---

## 2026-07-08 — Phase 2: Supervisor (신규 설계, 포팅 아님)

- **상태**: ✅ · **상세**: [history/003_supervisor.md](history/003_supervisor.md)
- **한 줄**: `SystemBus`의 유일 소비자 = **Supervisor**(`internal/rt`). 순수 함수 `Decide`(정책표) + `Run`/`Snapshot`/`Drain`. AUDIO_FATAL·코어 스테이지 THREAD_DIED → 주입받은 `cancel`을 idempotent 1회 호출해 graceful shutdown(강제 종료 없음). 사이드 브랜치(speech/segment) 사망은 Observe(PRD §8). `cmd/acu-sed-smoke`의 `bus_consumer`를 supervisor 스테이지로 대체.
- **결정**: [GD-038](decisions.md)(정책표)·[GD-039](decisions.md)(graceful-shutdown-only)·[GD-040](decisions.md)(AUDIO_ERROR escalation 유예)·[GD-041](decisions.md)(bus 단일 소비자)·[GD-042](decisions.md)(shutdown 메커니즘·배치).
- **검증**: 기본 게이트(`build/vet/gofmt/test -race`, supervisor 테스트 `-count=5` 무플레이크) + `-tags zmq/live/onnx` 빌드 불변 전부 green. 상세는 history 003.

---

## 2026-07-08 — Phase 2: Segment Extractor + ZeroMQ (신규 설계, 포팅 아님)

- **상태**: ✅ · **상세**: [history/002_segment_extractor_zeromq.md](history/002_segment_extractor_zeromq.md)
- **한 줄**: `segment_cmd`(Speech FSM 생산) 소비자 = `internal/segment` 추출 스테이지 — RingBuffer→원자적 PCM16 WAV(`.tmp`→rename)→`Notifier` 알림. ZeroMQ PUSH는 순수 Go `go-zeromq/zmq4`, `-tags zmq` 뒤(기본 빌드 CGO-free). 추출 로직은 `Notifier` 인터페이스 의존으로 tag-free·`-race` 전면 테스트.
- **결정**: [GD-033](decisions.md)(ZMQ 순수 Go+tag)·[GD-034](decisions.md)(Notifier 추상화)·[GD-035](decisions.md)(추출 경계: 교집합 저장/미래 clamp)·[GD-036](decisions.md)(PCM16 WAV writer)·[GD-037](decisions.md)(원자적 저장·명명).
- **검증**: 기본 게이트(`build/vet/gofmt/test -race`) + `-tags zmq/onnx/live` 빌드 불변 전부 green. 상세는 history 002.

---

## 2026-07-06 — Phase 2: Speech FSM (신규 설계, 포팅 아님)

- **상태**: ✅
- **대상**: `go_port/internal/speech`(신규), `go_port/internal/rt/tee.go`(신규), `go_port/internal/msg`(SegmentCmd 추가), `cmd/acu-sed-smoke`(옵션 플래그 배선)
- **한 일**: Speech FSM은 Python 원본 코드가 없는(PRD/todo 문서에만 존재, python_dev_status §10) 신규 설계 영역이라, 착수 전 (A)(B)(C) 계약을 사용자 승인받은 뒤 구현했다.
  - **(A) sed_score fan-out**: `rt.RunTee[T any](ctx, in, outs, streamTsOf, pollTimeout, threadName)` 제네릭 헬퍼 추가. **기본(Speech FSM 비활성)은 완전히 불변** — `sed.Run`이 `Wiring.SedScore`에 직접 쓰고 `detect.RunStage`가 직접 읽는 오늘과 동일한 단일 홉. `--enable-speech-fsm`일 때만 `sed.Run`의 출력 대상을 새 raw 큐로 바꾸고, tee가 raw의 유일한 소비자가 되어 `Wiring.SedScore`(detect)와 신규 speech 소비 큐로 복제한다. detect 골든 테스트는 큐를 전혀 거치지 않아(`Detector.ProcessScores` 직접 호출) fan-out 유무와 무관 — 구조적으로 회귀 불가능함을 `TestPipelineEndToEndWithSpeechFsm`(fan-out on 상태에서 detect 카운트가 fan-out off 테스트와 동일함)으로도 재확인.
  - **(B) SegmentCmd 메시지**: Python 원본 `messages.py`가 이미 정의해둔(생산자는 없었음) 스키마를 그대로 이식 — payload 세그먼트 종류를 `type`이 아닌 `segment_type`으로 둬 envelope 공통 필드와의 충돌을 피한다. `Reason`/`Meta`는 옵션(`omitempty`)으로 스키마 parity만 유지, 채우지 않음.
  - **(C) Speech FSM 계약**: 상태 4종(IDLE/SPEECH_CANDIDATE/SPEECH_ACTIVE/SILENCE_CANDIDATE, PRD §6.4 고정). evidence 라벨은 운영 YAML(`Python/src/configs/event_detection.yaml` `human_speech` 카테고리)의 5개 라벨(Speech/Conversation/Narration, monologue/Babbling/Whispering)을 그대로 채택, 신호=`EMA(max(evidence))`. 히스테리시스(Enter 0.35/Exit 0.20) + hold(CandidateHoldSteps=2)/hangover(SilenceHangoverSteps=6) + lookback(0.5s)/lookahead(0.2s)로 경계 산출. 순수 로직(`fsm.go`, 부작용 없음) + 스테이지(`stage.go`, detect.RunStage와 동일 폴링/취소/panic→THREAD_DIED 관용구).
- **파일**: `go_port/internal/speech/{config,fsm,stage}.go` + `{fsm,stage}_test.go`(신규 패키지), `go_port/internal/rt/tee.go` + `tee_test.go`(신규), `go_port/internal/msg/messages.go`(SegmentCmd/NewSegmentCmd 추가, 상단 주석 갱신), `go_port/cmd/acu-sed-smoke/main.go`(`--enable-speech-fsm` 플래그, fan-out/speech 스테이지 조건부 배선, segment_cmd 소비자+집계), `main_test.go`/`leak_test.go`(fan-out 회귀 + goroutine 누수 테스트 추가).
- **검증**: `go build ./... && go vet ./... && gofmt -l(clean) && go test -race ./...` **전부 통과**(`internal/speech`, `internal/rt`, `internal/detect`, `cmd/acu-sed-smoke` 포함). 추가로 `-tags live`, `-tags onnx`(CGO_ENABLED=1), `-tags 'onnx live'` 빌드도 확인. Speech FSM 자체 테스트: 정상 lifecycle(IDLE→CANDIDATE→ACTIVE→SILENCE_CANDIDATE→종료, 세그먼트 1건 + lookback/lookahead 산식 검증), CANDIDATE 조기 탈락(false trigger, 세그먼트 없음), 짧은 끊김 hangover 재활성(세그먼트 미분할, StartTs 보존), evidence=라벨 간 max. 스테이지 테스트: segment_cmd 발행+정규화, segment_cmd_queue full 시 DROP_NEW+QUEUE_FULL 이벤트, ctx 취소 즉시 반환, panic 무해 경로. `rt.RunTee` 테스트: 전체 출력에 복제, 취소 시 즉시 반환. cmd 레벨: fan-out on 상태에서 detect 카운트가 off 상태와 동일(parity 불변 증명) + segment_cmd 1건 + goroutine 누수 없음(20회 반복).
- **결정/노트**: [GD-029](decisions.md)(fan-out=rt.RunTee, 기본 off) · [GD-030](decisions.md)(SegmentCmd 스키마, segment_type) · [GD-031](decisions.md)(Speech FSM 계약 표). **알려진 한계(승인됨)**: ctx 취소로 SPEECH_ACTIVE/SILENCE_CANDIDATE 도중 스트림이 끝나면 미완성 세그먼트는 flush 없이 버려짐(Phase 2 스코프 밖으로 명시적 확정).
- **다음**: Segment Extractor Thread(PRD §6.5, segment_cmd 소비 → RingBuffer에서 오디오 추출 → wav 파일)·ZeroMQ 연동은 미착수. Speech FSM의 evidence/임계값은 실측 오디오로 튜닝 여지 있음(현재는 운영 YAML 값 차용, 실측 검증 안 됨).

## 항목 템플릿 (복사해서 사용)

```markdown
## <날짜 YYYY-MM-DD> — <마일스톤/작업명>

- **상태**: ✅ / 🔨 / ⏸
- **대상**: 어떤 패키지/요소 (plan §Cx)
- **한 일**: 핵심 구현 요약 (계약 중 무엇을 어떻게 옮겼는지)
- **파일**: 추가/변경된 주요 경로
- **검증**: `go build/vet/test` 결과, parity 골든 대조 결과(PASS/FAIL, 불일치 지점)
- **결정/노트**: 새 결정(GD-xxx 추가 시 링크), 트레이드오프, parity 주의점
- **다음**: 후속 작업 / 남은 이슈
```

---

## 2026-07-06 — LiveSource 디바이스 오류 복원력 하드닝 (GD-027/028)

- **성격**: 실시간 mic 캡처(LiveSource, 위 항목) 후속 하드닝 — 캡처 **중간** 디바이스 분리(USB 언플러그 등)를 crash 없이 흡수. 결정: [decisions.md](decisions.md) GD-027·GD-028.
- **대상**: `internal/audio`(`source.go`의 `ErrSource`, `input.go`의 `RunInput`/`waitRunning`/`RetryPolicy.ResetAfter`, `capture.go`의 `captureCore.resetAdapter`, `live.go`의 malgo Stop 콜백 연결), `cmd/acu-sed-smoke`(`source_live.go` 시그니처 갱신).
- **한 일**:
  - **A. ErrSource(순수 Go, tag 무관)**: `Source`의 선택적 확장 `Err() <-chan error`. 구현하는 소스는 `RunInput`이 실행 중에도 이 채널을 ctx.Done()과 함께 select — 전달되는 오류를 **Start() 실패와 동일한 경로**(AUDIO_ERROR emit → attempts++ → MaxRetries 초과 시 AUDIO_FATAL, 아니면 backoff 후 Start() 재호출로 reopen)로 흡수한다. 미구현 소스(FileSource 등)는 기존과 동일(ctx 취소까지 실행) — 회귀 없음.
  - **B. sustained 성공 리셋**: `RetryPolicy.ResetAfter`(신규, Go 전용, 0=비활성, 기본 30s) 이상 실패 없이 실행되면 연속 실패 카운터를 0으로 리셋(`waitRunning` 내부 1회성 타이머). 시간당 1회 수준의 드문 분리가 누적되어 FATAL로 이어지지 않게.
  - **C. LiveSource(tag live)**: malgo `DeviceCallbacks.Stop`(디바이스 정지 시 항상 호출)을 `errCh`에 연결하되 `stopping` 플래그로 의도적 `Stop()` 호출과 하드웨어 상실을 구분. reopen 시 `captureCore.resetAdapter()`로 리샘플러 상태만 재생성하고 **stream_ts 누적 카운터(outSamples)는 보존**(GD-028) — reopen 넘어 단조 증가, 불연속은 AUDIO_ERROR로만 표시.
  - **D.** `source_live.go`: 미사용이던 `NewLiveSource`의 `sink EventSink` 파라미터(죽은 코드, 아무 효과 없었음) 제거 — ErrSource/errCh 경로가 그 역할을 대체.
- **파일**: `internal/audio/{source,input,capture,live}.go` + `{input,capture}_test.go`, `cmd/acu-sed-smoke/source_live.go`.
- **검증**: 기본 게이트(CGO-free) `-race` green, `-count=10` 안정. `-tags live`, `-tags 'onnx live'` 빌드 OK.
  - **stub Source(`scriptedSource`, 순수 Go)**: 중간 실패(N블록 후 errCh) → AUDIO_ERROR(attempt/error detail) → backoff → `Start()` 재호출(reopen) → 재개 확인. sustained 정상(ResetAfter 경과) 후 실패 카운터 리셋 — MaxRetries=3에서 총 3회 실패(2연속+리셋 후 1회)에도 AUDIO_FATAL 미발생 확인(리셋 없으면 즉시 FATAL해 회귀를 정확히 잡아냄). 연속(리셋 없이) MaxRetries 초과 → AUDIO_FATAL 정확히 1회 + 종료 + reopen 없음. 반복 20회 후 goroutine 수 기준선 복귀(누수 없음, `-race`).
  - **단위(시간 의존 최소화)**: `backoff()` 지수 증가 + 5s cap 경계, `waitRunning` sustained 리셋 1회성·errCh 오류 반환·ctx 취소 반환.
  - **stream_ts 연속성(tag 무관)**: `captureCore.resetAdapter` 호출 전후 `outSamples` 보존 + 이후 블록 ts가 이전 누적 기준으로 이어짐(0으로 안 돌아감) 확인.
  - **실기 스모크(수동, tag live)**: 범위 밖(CI 제외) — 실제 mic 언플러그/재연결 테스트는 문서화만, 하드웨어 없이 stub으로 핵심 계약 검증.
- **결정/노트**: GD-027(ErrSource + 통합 retry 경로 + sustained 리셋), GD-028(stream_ts reopen 연속성). Python/src 무수정(원본에 이 경로 자체가 없음 — audio_input_thread.py는 mid-capture 실패를 다루지 않아 순수 Go 전용 하드닝). 대용량 자산 미추적.
- **다음(후속)**: RKNN FP16 백엔드, 크로스컴파일(타깃 CC + miniaudio/libonnxruntime). 실기 언플러그 스모크(수동/tag live, 문서화만).

## 2026-07-06 — 실시간 mic 캡처(LiveSource) + 캡처 경계 적응 (GD-013)

- **성격**: 파일 리플레이 밖 실사용 입력(실시간 mic). 캡처 경계에서 디바이스 포맷을 엔진 고정(16k mono float32)으로 흡수. 결정: [decisions.md](decisions.md) GD-013·GD-026.
- **대상**: `internal/audio`(Resampler·Adapter·captureCore 순수 Go, LiveSource tag live), `cmd/acu-sed-smoke`(--source).
- **한 일**:
  - **A. 캡처 라이브러리(GD-013)**: `github.com/gen2brain/malgo`(miniaudio, 크로스플랫폼 단일 C) 확정, build tag `live` 격리.
  - **B. 적응 레이어(순수 Go, tag 무관 — 핵심 자산)**: `Resampler`(유리수 폴리페이즈 FIR + **Kaiser windowed-sinc 안티앨리어싱**, 48k/44.1k→16k), `Adapter`(dtype int16→float32·downmix→mono·resample), `captureCore`(적응 + stream_ts).
  - **C. LiveSource(tag live, CGO)**: malgo 캡처 콜백(non-blocking) → captureCore → onBlock(16k mono). 디바이스 open 실패는 Start error → RunInput retry/AUDIO_FATAL(M5) 흡수.
  - **D. 러너**: `--source file|live` + `--capture-rate/-channels/-dtype/-device`. tag 없이 live 지정 시 명확한 에러.
- **파일**: `internal/audio/{resample,capture,live}.go` + `{resample,capture}_test.go`, `cmd/acu-sed-smoke/{source_live,source_nolive}.go` + main/backend 갱신. go.mod에 malgo.
- **검증**: 기본 게이트 CGO-free 9패키지 `-race` green.
  - 리샘플러(순수 Go 유닛): 통과대역 완벽 보존, **14kHz(>8k Nyquist) 93dB 안티앨리어싱 감쇠**, 스트리밍==단발 비트 동일, 비율/길이/DC gain/identity.
  - 적응: int16 스케일링, downmix, 48k 스테레오 int16→16k mono 체인, stream_ts=출력 샘플카운트 단조.
  - 통합(하드웨어 없음): 합성 48k 스테레오 int16 소스 → RunInput → RingBuffer(16k mono 적재) → ctx 취소 합류(-race).
  - **실기 스모크(mac CoreAudio, tag live)**: 실제 mic 캡처 성공 — dummy: sed_score 6, 실시간 캡처 타이밍 구동. `-tags 'onnx live'`로 **mic→logmel-onnx→CNN→detect** 풀 경로 실동작(sed_score 10, THREAD_DIED 없음). (비결정적 → CI 제외.)
  - tag 빌드: `-tags live`, `-tags 'onnx live'` 둘 다 OK.
- **결정/노트**: GD-013(malgo Accepted), GD-019 갱신(resample 해제→GD-026), GD-026(적응·stream_ts·config 분리). Python/src 무수정.
- **다음(후속)**: 중간 디바이스 분리(언플러그)→AUDIO_ERROR 승격+reopen, RKNN FP16 백엔드, 크로스컴파일(타깃 CC + miniaudio/libonnxruntime).

## 2026-07-06 — CNN-only(logmel→CNN) ONNX 백엔드 이식·배선

- **성격**: log-mel 프론트엔드(internal/logmel)를 소비하는 CNN-only ONNX 백엔드 + 러너 배선. RKNN FP16 실배포의 parity 앵커. 결정: [decisions.md](decisions.md) GD-025.
- **대상**: `internal/sed/onnx`(LogMelOnnxModel, tag onnx + 순수 Go 후처리), `cmd/acu-sed-smoke`(backend factory).
- **한 일**: `OnnxYamnetLogMelSedModel` 이식. pcm → logmel.Streamer(CPU) → (96,64) → CNN ONNX → class_scores.
  - **A**: `LogMelOnnxModel`(tag onnx) — logmel.Streamer 보유, 입력 rank 자동 배치((96,64)/(1,96,64)), sr 검증, output_0 vectorize + class map. 후처리(`vectorizeScores`)·config(`LogMelOnnxConfig`)는 **tag 밖 순수 Go**(유닛 테스트 tag 무관).
  - **B**: 골든 생성기 `tools/logmel/gen_logmel_onnx_golden.py`(import-only, OnnxYamnetLogMelSedModel fp32 CNN + 연속 윈도우) → `testdata/sed_logmel/stream_4`.
  - **C**: `--backend logmel-onnx`(-tags onnx). tag 없이 지정 시 명확한 에러. FileSource→input→ring→sed.Run(logmel-onnx)→sed_score→detect→event end-to-end.
- **파일**: `internal/sed/onnx/{logmel_config,logmel_model}.go`(+ helpers/golden 테스트), `cmd/acu-sed-smoke/{backend,backend_onnx,backend_noonnx,main}.go` 갱신, `tools/logmel/gen_logmel_onnx_golden.py`, `testdata/sed_logmel/`.
- **검증**: 기본 게이트 CGO-free 전체 `-race` green.
  - parity(tag onnx, GD-009): Go(logmel fft→CNN) vs Python class_scores **max|Δ| 1.4e-6 ≤ 1e-4**. **스트리머 fast-path 실작동**(FastRate 0.75, HopFrames 48).
  - end-to-end: FileSource(12s wav)→logmel-onnx→detect → sed_score 24/class_event 19/severity_change 3/severity_status 21/final WARNING — **Phase 1 waveform ONNX 경로와 동일 카운트**(교차 sanity). THREAD_DIED 없음.
  - 단위: vectorizeScores(1D/2D/reshape), config 기본값.
- **발견/수정**: `--force-batch-dim`(기본 true, waveform용)을 logmel-onnx에 적용하면 rank-2 CNN에 (1,96,64)를 넣어 "Invalid rank" 에러 → logmel-onnx는 **입력 rank 자동판별**로 수정(GD-025).
- **fp16**: 이 리포 fp16은 RKNN 전용(fp16 ONNX 없음) → RKNN 단계에서 배선(fp32 ONNX가 앵커). 인터페이스는 임의 CNN 경로 수용하도록 설계.
- **결정/노트**: GD-025. Python/src 무수정. 모델/wav 리포 미포함(GD-021).
- **다음(후속)**: RKNN FP16 백엔드(rknn 런타임, aarch64/CGO, Rockchip) — 이 ONNX 경로를 앵커로. LiveSource(GD-013). 크로스컴파일.

## 2026-07-02 — log-mel 프론트엔드 pure-Go 이식 (GD-011 유예 부분해제)

- **성격**: Phase 1 마일스톤 아님 — waveform→CNN-only(NPU 친화) 경로용 log-mel 선처리 라이브러리(후속 ONNX/RKNN 백엔드 공유). 상세 결정: [decisions.md](decisions.md) GD-024.
- **대상**: `internal/logmel`(순수 Go, CGO 없음). 대응: `logmel_frontend.py`.
- **한 일**: `yamnet_log_mel_from_waveform` + `YamnetLogMelStreamer`를 Go로 이식.
  - 알고리즘: mono(다채널 mean) → patch(최근 15600, 부족시 0-pad) → frame(96×400/step160) → ×window → zero-pad 512 → RFFT(257) → mag → mel matmul(257×64) → log(mel+1e-3) → (96,64).
  - **backend 2종**: `fft`(기본, 순수 Go radix-2 float64 FFT) / `matmul`(참조, float32 rfft_const_t; rfft 미커밋 → WithRFFTConstT 주입).
  - **Streamer**: hop 정렬 시 head 프레임 재사용·tail만 재계산(pad 영향 프레임은 재계산), 겹침 검증(정확→atol 1e-7)·shape/hop/overlap 미스매치 full fallback, stats, 무할당(scratch/더블버퍼).
  - **상수 자산**: npz 추출 `window.bin`+`mel_weights.bin`(≈67KB) 커밋 + sha256(PROVENANCE.txt), go:embed. npz==model.onnx initializer bit-identical 확인.
- **파일**: `internal/logmel/{logmel,fft,streamer}.go` + `{logmel,golden,streamer,bench}_test.go` + `scores_onnx_test.go`(tag onnx). `internal/logmel/assets/{window.bin,mel_weights.bin,PROVENANCE.txt}`. `tools/logmel/{gen_logmel_assets,gen_logmel_golden}.py`(import-only). `testdata/logmel/{exact_15600,pad_8000}`.
- **검증**: 기본 게이트(CGO-free) 9패키지 `-race` green.
  - parity(tolerance, GD-024): Go fft vs Python fft log-mel **1.2e-6**(tol 1e-4), Go matmul vs Python matmul **2.4e-7**(tol 1e-5, 로컬 rfft). **정본**: Go fft log-mel→CNN-only→class_scores max|Δ| **8.9e-7 ≤ 1e-4**(tag onnx).
  - 단위: framing/window/pad/무음(ln 1e-3)/다채널 downmix, **Streamer==full**(비트 동일)·hop 미정렬 fallback·overlap 미스매치·pad 프레임.
  - **성능(M1 Pro)**: full **0.58 ms/window(RTF 0.0012)**, streamer fast-path **0.30 ms 0 alloc(RTF 0.0006)**. 희소 mel(97.2% 0 삼각 필터뱅크 → nonzero 탭만 순회)로 **~4.2× 가속, 결과 비트 동일**(golden diff 불변).
- **결정/노트**: GD-024. Python/src 무수정. 커밋 자산은 소형 상수만(rfft_const_t·npz·모델 미커밋). CNN wrapper/RKNN 배선은 후속(API만 맞춤).
- **다음(후속)**: CNN-only ONNX wrapper(-tags onnx: logmel→CNN, class_scores parity), RKNN 백엔드, ComputeLevels/mel pairwise 하드닝(선택).

## 2026-07-02 — Phase 1 실환경 검증 (waveform ONNX end-to-end)

- **성격**: 마일스톤 아님 — **확정/측정** 로그. 상세: [validation_phase1.md](validation_phase1.md).
- **한 일**: 실제 ORT 1.22.2 + 실제 wav(Explosion_2 → 16k mono, 12.07s/24 windows)로 `-tags onnx` 러너를 end-to-end 구동하고 Python 레퍼런스와 대조.
  - **셋업**: ORT dylib(pip)를 `ORT_DYLIB_PATH`로 주입, `CGO_ENABLED=1 go build -tags onnx`, wav는 ffmpeg로 오프라인 16k mono 변환(GD-019). 재현 절차는 validation_phase1.md에 명령까지 기록.
  - **레퍼런스**: `tools/validate/gen_sed_onnx_reference.py`(import-only, SSoT 컴포넌트 사용, Go sed.Run 윈도잉만 재현) + `tools/validate/compare_events.py`.
  - **parity(GD-009)**: **PARITY OK** — 43 non-yamnet 이벤트 + 24 yamnet 프레임 ±1e-4 일치, 상태전이 프레임/라벨/레벨 정확 일치, 최대 수치차 **3.77e-6**. waveform 경로·level_gate·level_residual(`__loud_unknown__`)까지 실경로 검증.
  - **성능(M1 Pro)**: per-window 추론 **2.49 ms**, **RTF 0.0052**, e2e 12s 오디오 0.11s.
- **발견/하드닝**:
  - **F1(운영, 수정)**: 파일 리플레이는 realtime 페이싱 없어 ring<파일길이면 무음 손실/윈도우 스킵(24→19). `FileSource.DurationSeconds()`+러너 경고 추가, `--ring-buffer-seconds≥길이`로 해결(GD-023).
  - **F2(수치, 문서화)**: `ComputeLevels` rms가 numpy pairwise 합산과 ~1e-6 차 → aggregate ~3.77e-6 전파. 전이 무영향·±1e-4 이내(GD-023).
  - **엣지**: sr 불일치 명확한 에러, 무음 spurious 없음, ctx 취소 합류, **goroutine 누수 없음**(20회 반복), predict 에러 THREAD_DIED, backend tag 격리 — 회귀 테스트 추가(`leak_test.go`, `bench_onnx_test.go`, source DurationSeconds).
- **파일**: `docs/validation_phase1.md`(신규), `tools/validate/{gen_sed_onnx_reference,compare_events}.py`(신규), `internal/audio/source.go`(DurationSeconds), `cmd/acu-sed-smoke/main.go`(ring 경고) + `cmd/leak_test.go`, `internal/sed/onnx/bench_onnx_test.go`(tag onnx).
- **검증**: 기본 게이트 green, `-tags onnx` 빌드/parity/latency 통과. Python/src 무수정. 모델/wav·산출물 리포 미포함(GD-021).
- **후속(범위 밖)**: GD-013 LiveSource·realtime 페이싱(lag_s), 크로스컴파일·타깃 CPU RTF, ComputeLevels pairwise 하드닝(선택).

## 2026-07-02 — M7: `cmd/acu-sed-smoke` end-to-end 러너 (Phase 1 마감)

- **상태**: ✅
- **대상**: `internal/detect`(RunStage 스테이지), `cmd/acu-sed-smoke`(러너), `internal/msg`(yamnet_scores 실제 형태) (plan §C8·§4 M7, [decisions.md](decisions.md) GD-022)
- **한 일**: FileSource → input → RingBuffer → sed.Run(dummy|onnx) → sed_score → **detect 스테이지** → event_output 전체 파이프라인 조립·구동.
  - **detect 스테이지(A)**: `detect.RunStage(ctx, in *rt.Queue[msg.SedScore], out *rt.Queue[msg.Message], StageParams) (processed, err)` — `run_event_detection_thread` 계약 복제. 큐 empty→poll(ctx 취소 즉시 반환), `ProcessScores`→**4종 발행**: class_event(emit_class_events), severity_change(+active/repeat), severity_status(level≠NORMAL, active_categories는 snapshot에서 statusRank로 재계산), yamnet_scores(top-8 score 내림차순). panic→THREAD_DIED 승격 후 계속, max_steps 종료. **sed_score의 유일한 소비자**. (asr_trigger는 유예라 미배선.)
  - **msg**: `YamnetScores`를 실제 발행 형태(`top_scores`=`[label,score]` 정렬 리스트)로 정정(custom Marshal/Unmarshal). M4 placeholder(map) 대체.
  - **backend factory(B)**: `--backend dummy`(기본, CGO-free) | `onnx`(-tags onnx). `backend_noonnx.go`(dummy만+명확한 에러) / `backend_onnx.go`(onnx.New) tag 분리.
  - **러너(C)**: CLI 플래그(--wav/--backend/--model/--class-map/--config/--max-windows/--out/…). `rt.Build`→`Runner.Go`로 스테이지(input·sed·detect·event 소비자·bus 소비자) 기동. 종료: sed+detect 완료(WaitGroup)→context 취소→Runner.Wait 합류(누수 없음)→요약(발행 수·최종 severity·드롭). YAML은 M3 로더 재사용, 미지정 시 `detect.DefaultConfig()`.
- **파일**: `internal/detect/stage.go`(+DefaultConfig), `internal/msg/messages.go`(YamnetScores), `cmd/acu-sed-smoke/{main.go,backend.go,backend_noonnx.go,backend_onnx.go}` + 테스트(`stage_test.go`, `cmd/main_test.go`, `cmd/main_onnx_test.go`[tag onnx], msg yamnet 테스트).
- **검증**: `go build ./... && go vet ./... && gofmt -l ./(clean) && go test -race ./...` **전부 통과**.
  - **end-to-end(CGO-free)**: stub ramp Model(라벨 X 상승/하강)로 파이프라인 구동 → NORMAL→ATTENTION→WARNING 상승 후 하강 복귀(final NORMAL), class_event/severity_change/severity_status/yamnet_scores 발행 수 검증, ctx 취소 전 goroutine 합류·드롭 0(-race).
  - **detect 스테이지 단위**: 4종 발행·max_steps·severity_status active_categories 재계산·yamnet top-8(동점 label 정렬)·emit 플래그 off·ctx 취소.
  - **onnx tag(선택 게이트)**: `-tags onnx`+ORT+모델 존재 시 FileSource(16k 합성)→ONNX→detect 배선 확인(2프레임, yamnet 2, 무오류). 없으면 skip. 수치 parity는 M3/M6 골든이 담보.
  - onnx tag 빌드: `CGO_ENABLED=1 go build -tags onnx ./...` OK.
- **결정/노트**: GD-022(detect 스테이지 위치·event_output 다타입 큐·backend factory tag 격리). Python/src 무수정(`git status` 내용 무변경). **Phase 1(M0~M7) 완료** — 현황표 및 상단 요약 갱신.
- **다음(Phase 1 밖)**: log-mel exact·RKNN·ASR(유예), GD-013 LiveSource(Pending, 실기 스파이크), Supervisor/Segment/ZeroMQ(신규 설계). 착수 시 사용자 확인.

## 2026-07-02 — M6: `sed/onnx` waveform-input ONNX CPU 백엔드

- **상태**: ✅
- **대상**: `internal/sed/onnx` (plan §C7, [decisions.md](decisions.md) GD-011 waveform 기준선·GD-012 바인딩·GD-021 자산)
- **한 일**: Python `OnnxYamnetSedModel`(waveform 경로) 이식. log-mel/RKNN/ASR은 유예(미착수).
  - **바인딩(GD-012)**: `github.com/yalue/onnxruntime_go`(ORT C API CGO 바인딩). Python과 **동일 ORT**를 써 그래프 내 FFT op까지 동일 실행.
  - **CGO 격리**: 세션 코드는 build tag `onnx`(`model_onnx.go`)에만. tag 없는 기본 빌드는 **순수 Go**(config/prepare/aggregate/classmap/scores)만 → 나머지 경로 CGO-free. `sed.Model` 인터페이스 구현.
  - **prepare_waveform**: sr==16000 강제, `expected_num_samples`면 pad(뒤 0)/trim(**최근 유지**), 복사본 반환. (mono downmix는 캡처 경계에서 완료, 엔진 mono.)
  - **feed**: force_batch_dim→(1,N), 아니면 (N,)→실패 시 (1,N) 재시도. **output select**: 출력 순서 유지하며 첫 usable(ndim 1/2/3, size>0). **aggregate**: (T,C) 정규화 후 axis=0 max(기본)|mean. **class map**: CSV 3열 display_name(없으면 col0), 부족 시 class_{i}.
- **파일**: `internal/sed/onnx/{config,prepare,aggregate,classmap,scores}.go`(순수 Go) + `model_onnx.go`(//go:build onnx, CGO) + `helpers_test.go`(순수) + `golden_onnx_test.go`(//go:build onnx). 스캐폴드 doc.go 제거. `tools/golden/gen_sed_onnx_golden.py`(신규), `testdata/sed_onnx/{exact_15360,pad_8000}` + manifest. go.mod: onnxruntime_go v1.22.0.
- **검증**:
  - **기본(CGO 없이)**: `go build ./... && go vet ./... && gofmt -l ./(clean) && go test -race ./...` **전부 통과**(onnx 파일은 tag로 제외). onnx 순수 Go 커버리지 89.2%. helpers 테스트: prepare(pad/trim 최근유지/복사본), aggregate(1/2/3D max·mean), selectScores 순서·skip, classmap(헤더 skip·3열/1열·없음 관용), buildScores.
  - **onnx tag(parity, GD-009)**: `ORT_DYLIB_PATH=<libonnxruntime> CGO_ENABLED=1 go test -tags onnx`로 `testdata/sed_onnx` 2종 대조 → **max class_score diff 0(521 클래스, 비트 일치)**. 골든은 py310(onnxruntime 1.22.2)에서 `model_fixed_b1_15360.onnx`로 생성. ORT_DYLIB_PATH 미설정/모델 없음 시 `t.Skip`.
  - **크로스빌드 노트**: `CGO_ENABLED=1 go build -tags onnx ./...` OK(로컬). 타깃 배포는 타깃 `CC`+`libonnxruntime` 필요(GD-012).
- **결정/노트**: GD-012 Accepted(onnxruntime_go, **버전 핀** = ORT_API_VERSION 일치: ORT 1.22↔binding v1.22.0), GD-021(모델 런타임 경로·go:embed 금지·골든에 sha256). 골든 입력은 **결정적 합성 16k mono**(리샘플/실오디오 비결정성 회피; py310에 scipy 없음). Python/src 무수정(`git status` 내용 무변경). 모델 가중치 리포 미포함(gitignore).
- **다음**: M7(`cmd/acu-sed-smoke` 러너 확장) — FileSource→SED(ONNX/Dummy)→event detection→이벤트 출력 end-to-end 재현. ONNX 경로는 tag/플래그로 선택.

## 2026-07-02 — M5: `rt` wiring + context 종료 + FileSource + audio input 루프

- **상태**: ✅
- **대상**: `internal/config`(Settings), `internal/rt`(wiring/runner), `internal/audio`(Source/FileSource/input), `cmd/acu-sed-smoke` (plan §C8·C9, [decisions.md](decisions.md) GD-007·GD-018·019·020)
- **한 일**: 파이프라인을 조립해 모델 없이(DummyModel) **end-to-end**로 구동. Python god-object+콜백을 1:1 이식하지 않고 채널/context로 재설계.
  - **A. Settings(config)**: config.py Settings 대응, 기본값 동일(큐 maxsize 5종·system_event 256·16kHz/mono·ring 10s·window 0.96/hop 0.48). dtype는 float32 고정(GD-005)이라 제외.
  - **B. wiring(rt)**: `Build(settings) → *Wiring`가 RingBuffer + 큐 5종 + SystemBus + MetricsRegistry **생성만**. 드롭 정책 정확(sed_score/event_output/asr_* = DROP_OLD, segment_cmd = DROP_NEW + emit QUEUE_FULL, DEC-002). 여러 타입 큐는 `msg.Message` 마커 인터페이스로. `Runner`(rt): `Go(ctx,name,fn)`가 `defer recover()`로 panic→THREAD_DIED(bus) 승격, `Wait()`로 WaitGroup 합류. stop_event 대신 context.
  - **C. audio(C9)**: `Source` 인터페이스 + `FileSource`(순수 Go WAV 파서: PCM int16·IEEE float32, 다채널→mono 평균 downmix, →float32 [-1,1] dtype 적응). stream_ts=누적 샘플수/sr(결정적). `RunInput`(run_audio_input_thread 대응): RetryPolicy(5회·base 0.25s·max 5s 지수 backoff), Start 실패→AUDIO_ERROR+backoff, 초과→AUDIO_FATAL 후 종료, onBlock Append 실패→AUDIO_ERROR(non-fatal), ctx 취소 graceful. rt 비의존(AudioEvent sink, GD-018).
  - **D. cmd**: 얇은 `runPipeline`(테스트 재사용) — FileSource→RunInput→RingBuffer→sed.Run(DummyModel)→sed_score 소비자 + 버스 소비자, context 취소 + Runner.Wait 합류. main은 flag(-wav/-max-windows/…)+타임아웃.
- **파일**: `internal/config/config.go`, `internal/rt/{wiring,runner}.go`, `internal/audio/{source,input}.go`, `cmd/acu-sed-smoke/main.go` + 각 `*_test.go`. 스캐폴드 `doc.go`(config) 제거.
- **검증**: `go build ./... && go vet ./... && gofmt -l ./(clean) && go test -race ./...` **전부 통과**. 커버리지: config 100%, audio 90.9%, rt 93.8%, cmd 56.9%(main glue 제외, runPipeline 커버). 통합/취소 테스트 `-count=10` 안정. 테스트: WAV int16 스테레오 downmix·float32 mono·미지원포맷 에러·sr 불일치, FileSource block 경계+stream_ts, input retry→AUDIO_FATAL·start성공→cancel·ring 적재, Build 리소스+드롭정책(QUEUE_FULL 버스 전달), Runner panic→THREAD_DIED·cancel 합류, **end-to-end 5 window 발행·이벤트 없음·누수 없음**.
- **결정/노트**: GD-018(Settings 위치+audio↔rt 순환 회피: audio는 중립 AudioEvent sink), GD-019(FileSource sr 일치 요구, resample 유예, downmix/dtype만), GD-020(조립 cmd 얇게+Runner+context/WaitGroup). Python/src 무수정(`git status` 내용 무변경). ONNX(M6)·LiveSource(GD-013)는 미착수.
- **다음**: M6(`sed/onnx` waveform ONNX CPU) — GD-012(ONNX Go 바인딩) 확정 필요. 착수 전 사용자 확인.

## 2026-07-02 — M4: `msg`(메시지 스키마) + `sed` 루프 + DummyModel

- **상태**: ✅
- **대상**: `go_port/internal/msg`, `internal/audio`(레벨), `internal/sed` (plan §C5·C6·C7, [decisions.md](decisions.md) GD-017)
- **한 일**:
  - **msg(C5)**: `Base` 임베딩(type/schema_version=1/stream_ts, snake_case json) + **실제 발행 타입** struct(sed_score, class_event, severity_change[+active_categories, **+repeat_categories**], severity_status, yamnet_scores, asr_result, system_event). segment_cmd/event는 미구현이라 제외. `New*` 생성자가 공통 필드를 **"없을 때만"** 채움(Python `set_if_absent` = 호출자 값 우선). python_dev_status §6 불일치(yamnet_scores 미정의·severity_change repeat_categories) 반영.
  - **오디오 레벨(audio)**: `ComputeLevels(pcm, channels) → {Peak,Rms,PeakDbfs,RmsDbfs}` 이식(audio_levels.py). 다채널 mono 평균 collapse, **float32로 mean(x²)→sqrt**, `dbfs=20*log10(|v|+1e-12)`는 float64·floor -120, v<=0이면 -120. 빈 입력 {0,0,-120,-120}.
  - **sed 루프(C6)+DummyModel(C7)**: `Model` 인터페이스는 소비자(sed)에 정의(`Predict(pcm []float32, sampleRate int) (map[string]float64, error)`), `DummyModel`은 항상 `{name:0.0}`. `Run(ctx, rb, m, out *rt.Queue[msg.SedScore], p Params)`가 sed_thread.py 루프 계약을 정확히 복제: available_window nil→poll, next_end 초기화(oldest+window), window_start<oldest→oldest resync, next_end>newest→poll, ReadRange nil→resync+poll, predict→score_ts(window_end|mid)·lag=max(0,newest−msgTs)·levels→sed_score 발행(PutNowait, DROP_OLD), predict 에러/panic→THREAD_DIED 승격(crash 금지)·루프 계속, next_end+=hop, MaxWindows 종료. ctx 취소 시 select 기반 poll로 즉시 반환.
- **파일**: `internal/msg/messages.go`, `internal/audio/levels.go`, `internal/sed/{model,loop}.go` + 각 `*_test.go`. 스캐폴드 `doc.go`(msg,sed) 제거(패키지 doc→구현 파일).
- **검증**: `go build ./... && go vet ./... && gofmt -l(clean) && go test -race ./...` **전부 통과**. 커버리지: **msg 100%, audio 95.4%, sed 80%**. sed 루프는 결정적 replay(window/lag/levels/class_scores 정확), window_mid, **뒤처짐→oldest resync 경계**(overwrite로 [0.5,1.0] 건너뜀 확인, first-publish happens-before로 결정화), MaxWindows 종료, ctx 취소 즉시 반환, predict 에러/panic→THREAD_DIED. ComputeLevels는 **py310으로 Python `compute_audio_levels` 값을 뽑아 spot 대조**(mono/stereo/zeros/peak1). msg는 JSON 라운드트립·snake_case·normalize "없을 때만"·schema_version=1.
- **결정/노트**: [GD-017](decisions.md). MaxWindows<=0=무제한(Python None 대응, Go 관용). msg normalize StreamTs는 0.0을 "없음"으로 보는 typed-struct 한계(발행 경로 무해). ComputeLevels float32 누적은 numpy pairwise-sum과 큰 N에서 미세 차이 가능하나 detect parity 경로 밖이고 spot-check는 소入력(비트 근접). Python/src 무수정(`git status` 확인). ONNX/오디오 캡처(GD-012/013)·전체 wiring(M5) 미접촉.
- **다음**: M5(`rt` wiring + context 종료 + `audio` FileSource) — 파이프라인 기동/종료 end-to-end(모델 없이).

## 2026-07-01 — M3: `detect` (Event Detection) — 최엄격 parity 게이트

- **상태**: ✅
- **대상**: `go_port/internal/detect` (plan §C4, [decisions.md](decisions.md) GD-009 parity·GD-014 순회순서·GD-015 반올림·GD-016 골든확장)
- **한 일**: `event_detection.py` + `event_detection_config.py`를 Go 순수 로직으로 이식. **문법이 아니라 계약·상태전이·부동소수 연산 순서**를 복제.
  - 공용 타입: `ClassState`/`SeverityLevel`(iota+String(), Python enum value 문자열 일치), `stateRank[4]=[0,1,3,2]`, `stateMultiplier[4]=[0,0.5,1.0,0.25]`(int(state) 인덱싱).
  - config structs: json 태그를 dataclass 필드명(snake_case)과 일치 → 골든 `config.json`(=asdict) 그대로 Unmarshal. `NewDetector`가 카테고리/클래스를 **슬라이스**로 보관(GD-014 순회 순서), 조회만 map. class_fsms는 라벨 first-occurrence 위치·last-write(Python dict 의미)로 dedup.
  - 로직: `emaTracker`(첫 업데이트=raw), `classFsm.step`(post_onset 감소→subpattern bonus→clip→EMA→peak-hold(gamma∉(0,1)→0.85)→signal=max→상태머신→active_duration; 전이 raw_score=bonus 적용값), `aggregateFsm.step`(상승 순차 if로 다단 점프, emergency confirm pending/reset, 하강 hold 후 한 단계), `repeatTracker`, `Detector.ProcessScores`/`Snapshot`. 보조 메커니즘 전부 이식: subpattern(additive/mult/cap/anchor/min_rms), cooccur latch, repeat, level gate(weight·onset gate·silence), level_residual, sustained escalation, soft policy cap, score_influence.
  - 반올림(GD-015): decay_hold는 `math.RoundToEven`(Python banker's round 대응).
  - YAML 로더: `LoadConfigFromYAML`/`ParseConfigYAML`(yaml.v3) — `load_config_from_yaml` 동등. defaults deep-merge(카테고리/클래스/nested), sustained tier after_steps 오름차순 정렬, mode 검증, `max(1,..)`/clamp까지 복제.
- **파일**: `go_port/internal/detect/{state,config,detector,yaml}.go` + `{golden,yaml,detector}_test.go`. 스캐폴드 `doc.go` 제거(패키지 doc→state.go). `tools/golden/gen_detect_golden.py` 확장(per-frame rms + 메커니즘 9종). `go_port/testdata/detect/`(3→**12 시나리오**), `go_port/testdata/detect_yaml/`(YAML 교차검증). `go.mod`에 `gopkg.in/yaml.v3` 추가.
- **검증**: `go build ./... && go vet ./... && gofmt -l(clean) && go test -race ./...` **전부 통과**(detect 커버리지 **88.7%**). **골든 12종 전부 PASS**(GD-009: 상태전이 프레임 정확 일치 + 수치 ±1e-4). 보조 메커니즘 9종은 py310으로 Python 원본을 **import만** 해 생성한 골든으로 Python-권위 검증. YAML 로더는 Python `load_config_from_yaml`→asdict JSON을 정답으로 tolerant 대조(nil 슬라이스==[] , 수치 ±1e-9) + spot 검증. 순수 유닛(enum String, config JSON Unmarshal, scoreWeight, no-rms 경로).
- **결정/노트**: GD-014(순회 순서), GD-015(RoundToEven), GD-016(골든 확장). **원본 quirk 없음**(detect는 순수 float64라 머신 무관 재현). 기존 골든 3종 재생성 후 byte-identical 확인. missing-label 경고는 로그 전용이라 생략(출력 무영향). Python/src 무수정(참조·골든 생성 import만).
- **다음**: M4(`msg` + `sed` 루프 +DummyModel). 공용 타입(`ClassState`/`SeverityLevel`)은 여기서 정의 완료.

## 2026-07-01 — M2: `audio.RingBuffer`

- **상태**: ✅
- **대상**: `go_port/internal/audio` (plan §C3 RingBuffer, [decisions.md](decisions.md) GD-005 float32·GD-006 공유버퍼+RWMutex)
- **한 일**: Python `ring_buffer.py` 계약을 Go로 이식. GD-006대로 공유 메모리 + `sync.RWMutex` 구조 유지(lock-free/goroutine-owned 배제). 저장은 **interleaved `[]float32`(capacitySamples*channels) + stride** + `totalWritten int64`(절대 카운터) + `streamStartTs`(첫 Append 고정) + `started` 플래그(Python `Optional`의 nil 대체).
  - `AudioFormat{SampleRateHz, Channels}` (dtype는 float32 고정이라 필드 제거, GD-005).
  - `NewRingBuffer(format, capacitySeconds)`: `capacitySamples = round(cap*sr)`, **최소 1초(sr) 보장**. 잘못된 인자는 panic(Python ValueError 대응).
  - `Append(pcm, frames, streamTs)`: frames≤0 no-op, shape 부족 시 panic, 모듈로 인덱싱, wrap 시 2구간 copy, **oversized(frames≥cap)는 마지막 capacity만 정렬 보존**(tail 정렬). Writer는 `Lock`.
  - `AvailableWindow() (oldestTs, newestTs, ok)`, `ReadRange(startTs,endTs,allowPartial) ([]float32,bool)`(복사본 반환, 리더 격리), `ReadInto(dst,...) (n,bool)`(GD-006 할당 절감). Reader는 `RLock`. 범위 해석/복사는 `resolveRangeLocked`+`copyOutLocked`로 공유해 ReadRange==ReadInto 동치 보장.
  - ts↔샘플: `int(math.Round((ts-start)*sr))` (plan §C3 지시대로 math.Round).
- **파일**: `go_port/internal/audio/ring_buffer.go` (+ 스캐폴드 `doc.go` 제거 — 패키지 doc은 ring_buffer.go로 이동해 중복 방지), `ring_buffer_test.go`
- **검증**: `go build ./... && go vet ./... && gofmt -l internal/audio(clean) && go test -race ./...` **전부 통과**(커버리지 **94.9%**). 테스트: append/read 라운드트립, wrap 경계, oversized/overwrite, ReadRange nil(너무 과거/미래), partial 교집합, 반환/소스 복사본 격리, ts 반올림(math.Round), stream_start 오프셋, AvailableWindow, ReadInto==ReadRange 동치(작은 dst partial 포함), 멀티채널 stride, 1 writer×6 reader `-race`.
- **결정/노트**: **원본 quirk 보존** — `read_range`에서 frames==capacity(full window)면 Python은 `buf[:].copy()`로 **물리 버퍼 순서**를 반환(논리 oldest-first 아님). read 범위는 항상 ≤cap이라 frames>cap은 미발생, 실사용(window 0.96s<cap)은 안 밟음. parity 위해 그대로 복제하고 테스트로 고정. ts 반올림은 지시대로 `math.Round`(half-away-from-zero) — Python `round()`의 banker's rounding과 정확히 x.5에서만 다르나 ts가 샘플 카운트 유도라 x.5 사실상 미발생(무해, 코드 주석 명시).
- **다음**: M3(`detect`) — EMA/FSM 순수 로직 + YAML 로더. **가장 엄격한 parity 게이트**: `go_port/testdata/detect/` 골든 fixture 대조(±1e-4, FSM 전이 프레임 일치). 공용 타입(`ClassState`/`SeverityLevel`)도 여기서 정의.

## 2026-07-01 — M1: `rt` 큐/드롭 + metrics/event 골격

- **상태**: ✅
- **대상**: `go_port/internal/rt` (plan §C2 bounded drop 큐, §C8 SystemEvent/버스 골격, [decisions.md](decisions.md) GD-007)
- **한 일**: 스레드간 시스템을 Python god-object/콜백 1:1 이식이 아니라 **타입드 채널 backbone**으로 재설계(GD-007). 구현·리뷰·테스트 완료.
  - 제네릭 `Queue[T]` = buffered channel 래퍼. `PutNowait`은 fast-path `select/default`로 **절대 block 안 함**. full 시 (emit 훅→)정책 분기: **DROP_NEW**는 순수 채널(`incDropNew`+false), **DROP_OLD**만 내부 `sync.Mutex`로 "빼고-넣기" 원자화(`<-ch`로 하나 축출→`incDropOld`, 재삽입 성공 시 true). Python `queues.py`의 **Empty-race 폴스루**(축출 사이 비어지면 그대로 재삽입)와 **재삽입 실패 시 dropNew++**까지 동일 복제.
  - `QUEUE_FULL` 이벤트는 **드롭 처리 전** 발행(Python과 동일 순서). `segment_cmd`형(DROP_NEW+`EmitQueueFullEvent`)만 sink로 발행하며, sink는 `bus.Emit`(자체 DROP_OLD)에 배선 — 원시 채널 default-drop보다 관측성 우수.
  - `MetricsRegistry`(mutex, 큐 이름별 `DropMetrics{New,Old}`, `Snapshot()`은 **값 복사본** 반환). metrics/sink 모두 **nil-safe**(Python `if self._metrics:` 대응).
  - `SystemEventKind` 4종(AUDIO_ERROR/FATAL, THREAD_DIED, QUEUE_FULL) + `SystemBus`(내부 DROP_OLD 큐, 자신은 full 이벤트 미발행 → 무한루프 방지).
- **파일**: `go_port/internal/rt/{queue,metrics,event}.go` + `{queue,metrics,event}_test.go`
- **검증**: `go build ./... && go vet ./...` 통과, `go test -race ./...` 통과(커버리지 **90.3%**). 동시성 테스트 `-count=20` 반복 안정. 불변식 assert: `putsFalse==dropNew`, `putsTrue==received+dropOld`(완전 배출 remaining=0), `totalPuts==received+dropOld+dropNew`. 테스트: DROP_OLD 최신 N 유지+순서, DROP_NEW 신규 드롭+기존 보존, PutNowait non-block(타임아웃 가드), QUEUE_FULL 이벤트 detail(queue/maxsize)+drop_new, Snapshot 격리, 8 producer×4 consumer race, SystemBus DROP_OLD + sink 배선.
- **결정/노트**: [GD-007](decisions.md) 채널 backbone 확정. DROP_OLD는 한 호출이 `dropOld`(축출)와 `dropNew`(재삽입 실패)를 **둘 다** 올릴 수 있음(Python "Still full; drop newest"와 동일) → `putsTrue==received+dropOld`는 remaining=0에서만 성립. 큐의 full 이벤트 sink는 콜백 대신 `bus.Emit` 함수값으로 얇게 배선(전체 wiring은 M5).
- **다음**: M2(`audio.RingBuffer`) — single-writer/multi-reader, stream_ts range read, overwrite, `ReadInto`. 공용 타입(`ClassState`/`SeverityLevel`)은 M3(detect)와 함께.

## 2026-07-01 — 골든 파이프라인(detect) 구축

- **상태**: ✅
- **대상**: parity 검증 자산 (test_plan §L2)
- **한 일**: Python 원본을 **import만** 하는 골든 생성기 작성. 결정적 시나리오 3종을 `EventDetector.process_scores`에 통과시켜 프레임별 결과(class_transitions/severity_transition/snapshot)를 JSONL로 덤프. 이 샌드박스(Python 3.10.12 + numpy)가 py310과 동일해 fixture 실제 생성·검증 완료.
- **파일**: `tools/golden/gen_detect_golden.py`, `tools/golden/README.md`, `go_port/testdata/detect/{siren_gunshot_ramp,emergency_confirm,preset_siren_ramp}/{config,input,expected}.jsonl` + `manifest.json`
- **검증**: 출력이 smoke_phase4 기대 동작과 일치 확인 — 예) `siren_gunshot_ramp`: NORMAL→ATTENTION→WARNING→EMERGENCY→(디케이)WARNING, `emergency_confirm`: confirm_steps=2 지연 확정(pending).
- **결정/노트**: [GD-010](decisions.md) 골든 생성 방식. detect 로직은 순수 float64라 머신 무관 재현. 골든 스키마: `expected.jsonl` 한 줄 = 한 프레임, 주 신호는 `snapshot.aggregate_score`.
- **다음**: M3(detect) 구현 시 이 fixture로 즉시 parity 대조.

## 2026-07-01 — M0: 스캐폴드

- **상태**: 🔨 (스캐폴드 완료; 공용 타입은 M1과 함께)
- **대상**: go_port 골격 (plan §4 M0)
- **한 일**: Go 모듈 초기화 + 도메인 그룹형 패키지 스캐폴드 생성. 각 패키지에 `doc.go`(패키지 선언 + 대응 Python 모듈 주석) 배치. 초기 Python 1:1 미러링 구조에서 도메인 그룹형으로 재구성.
- **파일**: `go_port/go.mod`(module `github.com/acuris/pytogo`, `go 1.23`), `go_port/internal/{config,msg,rt,audio,sed,sed/onnx,detect}/doc.go`, `go_port/cmd/acu-sed-smoke/main.go`, `go_port/README.md`, `go_port/testdata/`
- **검증**: (Go 툴체인 있는 환경에서) `go build ./...` 예정.
- **결정/노트**: [GD-003](decisions.md) 구조, [GD-004](decisions.md) go 1.23. `runtime` 이름은 표준 라이브러리 충돌로 배제 → `rt`.
- **다음**: 공용 타입(`ClassState`/`SeverityLevel`/stream_ts) 정의 후 M1(`rt` 큐/드롭) 착수.

---

*가장 위가 최신. 새 페이즈 완료 시 템플릿을 복사해 맨 위(현황 표 아래)에 추가하고, 진행 현황 표의 상태·완료일을 갱신한다.*
