# 032 — Ambarella 관련 문서 정정 + arm64 크로스 빌드 절차 기록

> 실행: 2026-11-04. SIREN 루트 총괄 세션이 `pytogo` 에이전트에 맡긴 문서 작업(사용자 요청). 프롬프트 파일은 없다.
> 코드 변경 없음, 결정 변경 없음(GD-092까지 그대로). **보드에 접속하지 않았다**(ssh 포함 하드웨어 사용 없음).

## 한 일

1. Ambarella 보드에 관한 현재 상태 문서(`docs/handoff.md`, `README.md`, `docs/impl_history.md` 인덱스)에서 틀리거나 낡은 내용을 고쳤다.
2. 2026-11-04 사용자 확인 사항을 기록했다(아래 §사용자 확인).
3. 지금까지 미추적 로컬 스크립트(`acu-run.sh`, `.gitignore` 대상)에만 있던 **linux/arm64 크로스 빌드 절차**를 이 문서에 남겼다(아래 §크로스 빌드). handoff·README에서 이 문서로 링크한다.
4. `tools/board/run_ambarella.sh` 머리말 주석 한 줄 정정(027 → 028).
5. 지난 히스토리(026·028·030) 본문은 그 시점의 기록이라 다시 쓰지 않고, 정정할 사실을 아래 §정정에 모았다.

## 사용자 확인 (2026-11-04)

- 사용자: **"현재 암바렐라 개발보드에서는 잘 돈다."** — 2026-11-04 사용자 확인으로 기록한다.
- 이 작업에서는 보드에 접속하지 않았다. 따라서 보드에 올라간 바이너리 버전, 설정(정규화·48kHz·DMIC 210), 실행 여부는 이번에 직접 확인하지 않았다.
- **데모(예정 2026-10-26)**: 예정일이 지났고, 실시 여부와 결과는 repo에 기록이 없다. 사용자도 이번에 말하지 않았다. 결과를 추정해 적지 않는다.

## 크로스 빌드 (맥 → linux/arm64, 전체 기능)

출처: 로컬 `acu-run.sh`의 `build_arm64`(028에서 보드 바이너리를 만든 명령). repo에는 지금까지 없었다.

**준비**: Go 1.25 이상(GD-092), zig(`brew install zig` — C 크로스 컴파일러로 쓴다). 타깃 C 라이브러리·헤더를 따로 받을 필요는 없다. ORT 헤더는 `onnxruntime_go`가 갖고 있다.

```bash
cd go_port
CGO_ENABLED=1 GOOS=linux GOARCH=arm64 \
  CC="zig cc -target aarch64-linux-gnu.2.27" \
  CXX="zig c++ -target aarch64-linux-gnu.2.27" \
  go build -tags 'onnx live zmq' -o bin/acu-sed-linux-arm64-full ./cmd/acu-sed
```

- 출력 `go_port/bin/acu-sed-linux-arm64-full`(`go_port/bin/`은 gitignore).
- 태그: `onnx`(ONNX Runtime, CGO) · `live`(malgo/miniaudio 라이브 캡처, CGO) · `zmq`(순수 Go ZeroMQ PUSH). `--web` 모니터는 기본 빌드에 들어 있다.
- **ORT는 링크하지 않는다.** `onnxruntime_go` v1.22.0이 실행 시 `ORT_DYLIB_PATH`의 라이브러리를 dlopen하고 C API 22를 요청한다. 22 이상을 제공하는 ORT면 된다 — Ambarella 보드는 venv의 `libonnxruntime.so.1.25.1`로 동작(GD-087 (B)), 맥은 1.22.2.
- miniaudio도 ALSA·PulseAudio 라이브러리를 실행 시 연다. 보드에는 `--capture-backend alsa`로 ALSA를 쓴다(GD-086).
- `aarch64-linux-gnu.2.27`의 2.27은 `acu-run.sh`에 있던 값 그대로다. 2.27을 고른 이유는 기록에 없다.

**2026-11-04 확인(맥, Go 1.27.3 darwin/arm64, zig 0.17.0)**: 위 명령을 출력 경로만 시스템 임시 디렉터리로 바꿔 실행해 빌드 성공. 결과는 ELF 64-bit aarch64, 동적 링크(`/lib/ld-linux-aarch64.so.1`), 약 20MB. 요구하는 glibc 심볼 버전은 최대 `GLIBC_2.17`(`strings -a … | grep GLIBC_`)이다. 028 보드 표의 "바이너리 요구 2.17"과 맞는다. 이 바이너리를 보드에서 실행해 보지는 않았다.

### 보드 업데이트 (Ambarella, `ssh cpro`)

028의 업데이트 절차(`./acu-run.sh build-arm64` → `pkill -INT acu-sed` → scp → `BG=1 ./run.sh`)를 030의 `run.sh` 하위 명령에 맞게 다시 쓴 것이다. **이번에는 실행하지 않았다**(하드웨어 금지).

```bash
# 맥, repo 루트에서. 위 크로스 빌드 후
ssh cpro '/mnt/data/siren/run.sh stop'          # 실행 중인 바이너리는 덮어쓸 수 없다(Text file busy)
scp go_port/bin/acu-sed-linux-arm64-full cpro:/mnt/data/siren/acu-sed
ssh cpro '/mnt/data/siren/run.sh'               # 정리 → 믹서 고정 → 백그라운드 시작 → 웹 확인
```

- 설정·모델·`run.sh`(= `tools/board/run_ambarella.sh`)도 같은 방식으로 `/mnt/data/siren/` 아래에 scp한다. 루트 파티션(여유 22MB)에는 쓰지 않는다(GD-087 (A)).
- **배포할 때 커밋을 기록한다**: 지금 보드 바이너리가 어느 커밋에서 빌드됐는지는 기록이 없다. 다음 배포부터 `git rev-parse --short HEAD`(작업 트리에 변경이 있으면 그 사실도)를 그 작업의 history에 적는다.

### RockChip에 다시 쓰기

같은 명령으로 RockChip(linux/arm64)용 바이너리도 나온다. **RockChip에서는 미시도**다. 보드 쪽에서 확인할 것: glibc 2.17 이상, aarch64 `libonnxruntime.so`(C API 22 이상, `ORT_DYLIB_PATH`), ALSA 캡처 장치 이름과 포맷, 보드 실행 스크립트. CM3(RK3566)는 2026-07-23 소스를 보드로 옮겨 보드에서 빌드하려다, 보드에 rsync가 없고 `apt install rsync`가 radxa 벤더 패키지 의존성 문제로 실패한 지점에서 중단했다([HandOff_2026-07-23.md](../HandOff_2026-07-23.md) §5). 그 문서도 다음 단계로 "mac에서 zig cc → 바이너리만 배포"를 적어 두었다. 이 방법이면 보드에 Go·gcc·소스가 필요 없고 바이너리·모델·설정만 보내면 된다.

## 정정 (지난 문서 본문은 그대로 둔다)

| 위치 | 적힌 내용 | 사실 | 근거 |
|---|---|---|---|
| [026](026_web_monitor.md) §알려진 한계 | "Ambarella 보드의 ORT(1.22 필요)" | 1.22가 필요한 것이 아니라 **C API 22 이상**이면 된다. 보드는 1.25.1로 동작 | 028 §설치, GD-087 (B) |
| [028](028_ambarella_board_bringup.md) §설치 "업데이트" | `./acu-run.sh build-arm64`로 빌드 | `acu-run.sh`는 미추적 로컬 스크립트라 repo에 없다. repo 안의 절차는 이 문서 §크로스 빌드. `BG=1 ./run.sh`는 030 이후 필요 없다(`./run.sh`가 백그라운드) | `.gitignore`, 030 §4 |
| [028](028_ambarella_board_bringup.md)·[030](030_board_audio_normalize.md) §다음 할 일 | 데모(10/26) 리허설 | 예정일이 지났고 실시 여부·결과 기록 없음 | 2026-11-04 기준 repo 기록 |
| [030](030_board_audio_normalize.md) §다음 할 일 | "**031** and_gate detect 연결" | 031은 go 지시어(GD-092), 032는 이 문서. and_gate 연결은 033 이후 번호 | history 031·032 |
| `docs/handoff.md` | "★데모 2026-10-26(월)★"을 할 일로 표시 | 위와 같음 — 고침 | — |
| `docs/handoff.md` | "다음은 GD-032 순서: 크로스컴파일/배포 → RKNN" | 크로스 빌드·배포는 Ambarella(데모용 추가 타깃)에서 이미 했다. GD-032 기준으로 남은 것은 RockChip 배포 → RKNN — 고침 | 028, GD-087 |
| `docs/handoff.md` | `thought/2026-07-23_sed_class_weight_review.md` "미커밋" | 커밋 `c361698`에 들어 있다. P4 착수는 여전히 사용자 판단 대기 — 고침 | `git log` |
| `docs/handoff.md` §검증 게이트 | "ORT 1.22 + ORT_DYLIB_PATH 필요" | C API 22 이상 — 고침 | GD-087 (B) |
| `docs/impl_history.md` 머리 요약 | "다음/유예: 크로스컴파일·배포(Rockchip arm64)" | RockChip 배포는 남았지만 크로스 빌드는 확보됨 — 고침 | 028 |
| `tools/board/run_ambarella.sh` 2행 | "027 보드 실측 기준" | 보드 실측은 028 — 고침 | 028 |
| `README.md` | 상태 "계획·설계·…·골든 파이프라인 확립 완료", 패키지 6개·러너 1개만, arm64 빌드는 CGO-free 명령뿐, Ambarella 언급 없음 | 현재 구조·타깃·전체 기능 크로스 빌드·handoff 링크로 고침 | — |

## 변경 파일

- `docs/history/032_ambarella_docs_correction.md`(신규)
- `docs/handoff.md` — 현재 상태 머리, Ambarella 항목·데모 항목, 검증 게이트의 ORT 표기, CM3·RockChip 배포 항목, GD-032 항목, P4 메모, 번호 안내
- `docs/impl_history.md` — 현황표 032 행, 머리 요약의 다음/유예, 032 항목
- `README.md` — 저장소 구조, 문서 표(handoff 진입점), 빠른 시작(전체 기능 크로스 빌드), 타깃 절, 현재 상태
- `tools/board/run_ambarella.sh` — 2행 주석만

## 검증

- `cd go_port && go build ./... && go vet ./... && go test ./...` — 변경 전후 green(문서·주석만 변경).
- 크로스 빌드 명령 실행 확인(위 §크로스 빌드, 출력은 시스템 임시 디렉터리 — repo에 산출물 없음).

## 결정

새 결정 없음. GD-032(RockChip 우선)·GD-087(Ambarella는 데모용 추가 타깃)·GD-091(보드 오디오 기준선)은 그대로다. 결정 기록과 실제 사이에 충돌은 찾지 못했다.

## 이번에 고치지 않은 것

- **`CLAUDE.md` §범위**: 타깃이 "mac/Linux CPU → RockChip NPU(GD-032)"로만 적혀 있다. GD-087에 따라 Ambarella CV72를 데모용 추가 타깃으로 한 줄 넣는 것이 맞지만, 이번 작업에서는 `CLAUDE.md`를 고치지 않았다(에이전트 설정 파일 — 사용자가 직접 승인해야 한다). → **2026-11-04 사용자 승인으로 후속 커밋에서 아래 문구 그대로 반영했다.** 제안 문구: "- **데모용 추가 타깃(GD-087)**: Ambarella CV72 개발보드(CPU 실행, `tools/board/run_ambarella.sh`). 제품 타깃 순서(GD-032)는 바꾸지 않는다. NPU(CVflow)는 미착수."
- `.claude/agents/go-porter.md`의 "go.mod는 `go 1.23` 유지" — GD-092로 낡았다(Ambarella와 무관, 에이전트 설정이라 고치지 않음).
- 미추적 `acu-run.sh`의 `build_arm64` 끝 안내 "보드에 ORT_DYLIB_PATH=<libonnxruntime.so 1.22> 필요" — C API 22 이상이 맞다. repo 밖 파일이라 고치지 않음.
- `docs/HandOff_2026-07-23.md` — 날짜가 붙은 과거 기록이라 그대로 둔다.

## 알려진 한계 / 남은 일

- **장시간 안정성**(몇 시간 연속) 미확인.
- **부팅 자동 시작**(systemd) 없음 — 보드 설정 변경이라 사용자 결정 필요.
- **NPU(CVflow)** 미착수 — 지금은 CPU 실행(028 실측 엔진 ~11%/코어 하나).
- **보드 바이너리↔커밋 대응 미기록** — 다음 배포부터 기록(§보드 업데이트).
- **실시간 입력의 Python 대조 없음** — 보드에서 한 것은 크로스 컴파일한 골든 fixture 테스트(detect·logmel·audio·asr PASS, 028)뿐이다. 보드 마이크 실시간 입력을 같은 입력으로 Python과 대조한 적은 없다.
- 그 밖에 GD-087 (F)의 미결: 보드 마이크 감지 품질, 보드별 음량 하한(−48dB 후보), 시연 거리별 DMIC.

## 다음 할 일

handoff의 다음 할 일 그대로(027 후속 음악 오탐 측정, Scream 헤드 positive 확충 → and_gate detect 연결(033 이후), RockChip 배포 → RKNN).
