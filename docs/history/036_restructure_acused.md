# 036 — AcuSed 재구성: 공통 엔진 + 플랫폼별 폴더

> 실행: 2026-11-27. 프롬프트 파일 없이 대화에서 진행. [GD-094~097](../decisions.md).
> 배경: Python에서 옮기면서 입력 소스·플랫폼·옵션이 한 실행 파일에 섞였다(플래그 39개, 한 폴더, 실행 조합은 스크립트가 들고 다님).
> 이 엔진은 SEIREN(멀티센싱 상황 판단, Go)의 소리 모듈이고, 맥(개발)·Rockchip(SEIREN)·Ambarella(CCTV 플러그인) 세 플랫폼에서 쓴다.
> 사용자 요구: 메인 모듈 분리, 플랫폼별 폴더가 메인을 가져다 씀, 플랫폼별 오디오 입력·설정 정리, Ubuntu에서 git으로 받아 플랫폼별 빌드.

## 사용자 결정 (2026-11-27)

| 항목 | 결정 |
|---|---|
| 저장소 | GitHub `Milesgo/AcuSed`(비공개). 원격 `origin = git@github.com-milesgo:Milesgo/AcuSed.git`(사용자 SSH 별칭). 첫 push는 재구성 전 `e8a7171` |
| 이름 | 프로젝트 AcuSed(PyToGo는 포팅 때 이름), 모듈 `github.com/milesgo/acused`(Go 관례 소문자), 실행 파일 `acused` |
| SEIREN 연동 | SEIREN이 **import**, 종합 판단은 SEIREN → 공개 API 필요 |
| 백엔드 | 공통 ONNX, RKNN 등 플랫폼 전용은 나중에 플랫폼 폴더 아티팩트로 |
| 자산 | 플랫폼 폴더 안에 복사, git 제외 |
| 빌드 | 크로스 툴체인 만들지 않음 — 소스는 GitHub, 각 플랫폼 환경(Ubuntu + SDK)에서 빌드 |
| 입력 | 맥 USB(XVF3800 포함), Rockchip은 I2S를 믹서(ALSA) 장치로(예정), Ambarella는 플러그인 인터페이스 |
| 순서 | 맥 + Ambarella 먼저, Rockchip은 자리만 |

## 한 일 (커밋 순)

| 커밋 | 내용 |
|---|---|
| `36e52f4` | GD-094~097 기록 |
| `06daa12` | `go_port/` → 저장소 루트(`git mv`), 모듈 경로 `github.com/milesgo/acused`. 테스트의 Python 모델 상대 경로, golden manifest·생성 스크립트·eval 설정, `.gitignore`, 보드 스크립트 경로 |
| `823daa5` | 판정 규칙 `configs/engine/` 4개 파일 + `internal/rules` 로더 |
| `f54d713` | 공개 API `acused` + `source/`·`backend/onnx/`·`sink/` + `internal/platform`(설정·실행기) + `platforms/mac`·`ambarella` main + 설정. 옛 `cmd/acu-sed`·`internal/app` 팩토리 삭제, 개발 도구 `cmd/acused-eval`·`acused-smoke`, 옛 `event_detection.yaml` 삭제 |
| `e2c906f` | 플랫폼 패키징: ambarella `build.sh`·`make_bundle.sh`·`run.sh`(tools/board에서 이동), mac `build.sh`, README·ASSETS.md 3종 |
| (이 문서 커밋) | 웹 모니터 표기 SIREN → SEIREN(탭 제목·머리글), README·CLAUDE.md·handoff·인덱스 |

## 구조

```text
acused.go            공개 API(package acused): Run · Options · Features · DefaultFeatures · LoadRules · DefaultRules
                     타입 별칭 Source · ErrSource · Model · AsrModel · Notifier · Message · ClassEvent · SeverityChange …
source/              File · Ipnc · WithDump · Device(-tags live)
backend/onnx/        NewSED(waveform | logmel) · NewASR · Shutdown (-tags onnx, 없으면 오류) — LibraryPath 또는 ORT_DYLIB_PATH
sink/                Console · JSONL · Fanout · sink/web(Monitor) · sink/zmq(-tags zmq)
internal/rules       판정 규칙 로더(디렉터리 = 4개 파일, 파일 = 한 파일의 섹션)
internal/platform    플랫폼 설정 config.yaml(모르는 키 오류, 설정 파일 기준 상대 경로) + 실행기(종료 코드 0/1/2) + 개발 도구용 DevModel
internal/app         파이프라인(팩토리는 빠지고 Run만)
platforms/mac        main(입력 device | file) · config.yaml · build.sh · README · ASSETS.md · assets/
platforms/ambarella  main(입력 ipnc | device | file) · config.yaml(CCTV) · config-devboard.yaml · build.sh · make_bundle.sh · run.sh ·
                     devboard/asound.conf · README · ASSETS.md · assets/
platforms/rockchip   README(자리만)
configs/engine       detect.yaml · speech.yaml · asr.yaml · composite.yaml
```

- **검출기 감싸는 순서**(normalize → siren → impulse → composite)는 `acused.Run` 안으로 옮겼다(GD-090 계약 그대로).
- **입력 선택은 플랫폼 main이 한다**: 맥은 device·file만, Ambarella는 ipnc·device·file. 지원하지 않는 `audio.source`면 준비 오류(2).
- **플래그**: `--config`와 시험용 덮어쓰기(`--wav`·`--source`·`--web`·`--name`·`--jsonl`·`--dump`·`--ring-buffer-seconds`·`--log-verbose`·`--timeout`·`--print-config`)뿐. 시작할 때 입력·백엔드·기능을 한 줄로 남긴다.
- **ORT 라이브러리**: 설정 `backend.ort_library`(설정 파일 기준 경로) — 비우면 환경변수 `ORT_DYLIB_PATH`. 맥 자산은 `assets/lib/libonnxruntime.dylib`(1.22.2), Ambarella는 `libonnxruntime.so.1.25.1`.
- **Ambarella 묶음**: `acused/`(실행 파일·run.sh·config 2종·`rules/`·`assets/`·`etc/asound.conf`·BUILD_INFO·MANIFEST.md5). 묶음 안에서는 `rules: rules`로 바꾼다. 보드 설치 위치 `/mnt/plugin/acuris/acused`(예전 `siren`). 로그 `/tmp/acused.log`.
- **빌드 태그**는 그대로(onnx·live·zmq) — 태그 없는 빌드·테스트는 CGO 없이 통과(GD-096 C).

## 검증

```
게이트(GOWORK=off): go build/vet ./... · go test ./... 21 패키지 green · -tags 'onnx live zmq' 21 패키지 green(ORT 1.22.2)
-race: acused · internal/platform · app · audio · rules green
CGO 없는 linux/arm64 빌드 green · ZIG=1 platforms/ambarella/build.sh → ELF aarch64 · make_bundle.sh → acused-e2c906f.tar.gz(29MB)
규칙 분할: 4개 파일을 이어 붙이면 원본과 diff 없음 · 분할 디렉터리 vs 원본 파일 로드 결과 reflect.DeepEqual
```

**동작 동일성(맥 실음원)**: 총성·사이렌·충돌·싸움 녹음을 이은 8분 음원(1007프레임)을 재구성 전 바이너리(`acu-sed`, 같은 플래그)와 새 바이너리(`platforms/mac` + 같은 값의 설정)로 돌려 JSONL 비교.

| | 재구성 전(1회) | 재구성 전(2회) | 재구성 후 |
|---|---|---|---|
| sed_score · class_event · severity_change · severity_status · yamnet_scores | 1007 · 714 · 79 · 793 · 1007 | 같음 | 같음 |
| ASR 외 2,593개 메시지 | — | 1회와 순서까지 동일 | 1회와 순서까지 동일 |
| ASR 결과 3개 | 2번째 구간 240.9~243.4 | 2번째 구간 453.1~455.6 | 2회와 동일 |

- ASR 결과 하나가 실행마다 흔들리는 것은 **재구성 전부터 있던 것**이다 — ASR 수집 대기가 벽시계 기준이라(asr.yaml 주석) 파일을 빠르게 돌리면 구간이 달라진다. 재구성으로 생긴 차이는 없다.

**보드**: (아래 "보드 확인" 참고)

## 함께 고친 것

- 웹 모니터 표기 SIREN → **SEIREN**(탭 제목·머리글, 루트 표기 규칙). 내부 변수 `SIREN_SERVED`는 그대로.
- 지난번(035 이후) "run.sh가 래퍼 PID를 보여 준다"고 했던 것은 **잘못 짚은 것**이었다 — PID가 바뀐 이유는 사용자가 `./run.sh`를 다시 실행했기 때문이다. run.sh 동작에는 문제가 없었다.

## 알려진 한계 · 바깥 영향

- **상위 SED 워크스페이스**(루트 총괄 소관): `go.work`의 `./PyToGo/go_port`, 루트 `.gitignore`, 루트 `CLAUDE.md`(§3 표·§4.2 `pytogo` 에이전트·"하위 저장소에 remote 없음"), `.claude/agents/pytogo.md`·쓰기 보호 hook 경로가 옛 경로·이름이다. 갱신 전까지 Go 명령은 `GOWORK=off`. 폴더 이름 `PyToGo` → `AcuSed` 변경도 총괄 작업과 함께(로컬 Claude 메모리 경로도 같이 옮겨야 한다).
- `.claude/settings.json`의 옛 경로 허용 항목은 건드리지 않았다(권한 설정 — 동작 영향 없음).
- 루트의 `acu-run.sh`(미추적, 개인 경로)·`test_16k_smoke.wav`는 그대로 남아 있다 — 더 쓰지 않는다.
- Rockchip은 README뿐. XVF3800 I2S 채널 선택은 실제 장치가 나오면 `source.Device`에 추가한다.
- `cmd/acused-eval`·`acused-smoke`는 개발 도구라 옛 플래그 방식을 유지했다(규칙만 새 로더).

## 다음 할 일

- CCTV 보드에 `acused-e2c906f` 이후 묶음 설치·확인(아래).
- 루트 총괄: `go.work`·루트 문서·에이전트 경로 갱신 + 폴더 이름 변경(계약 변경 요청).
- 기존: CPRO 플러그인 오디오 품질 회신 대기(034), Rockchip 플랫폼(SEIREN) 착수 시 `platforms/rockchip`.

## 보드 확인

(설치 후 기록)
