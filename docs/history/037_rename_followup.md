# 037 — 폴더 이름 변경(PyToGo → AcuSed) 뒤 정리 + 루트 SD-011 반영

> 실행: 2026-11-27. 프롬프트 파일 없이 대화에서 진행(콜드 스타트 — 폴더 이름이 바뀌어 이전 세션이 이어지지 않음).
> 앞 작업: [history/036](036_restructure_acused.md)(AcuSed 재구성, GD-094~097). 루트 결정: `../../Docs/decisions.md` **SD-011**(양산 구성), **SD-012**(AcuSed 재구성).
> 코드 동작 변경 없음. 하드웨어 사용 없음.

## 배경

- 저장소 폴더가 `Acuris/SED/PyToGo` → **`Acuris/SED/AcuSed`**로 바뀌었다(`mv`, git 이력 그대로, 시작 HEAD `6196082`).
- 루트 총괄이 끝낸 것(루트 커밋 `2745da7`): 루트 `go.work` 항목 `./PyToGo/go_port` → `./AcuSed`, 루트 `.gitignore` `/AcuSed/`, 루트 에이전트 `pytogo` → `acused`, 루트 결정 SD-012.
- 그래서 036이 남긴 "상위 `go.work`가 갱신되기 전까지 `GOWORK=off`" 안내가 더는 맞지 않고, 036 재구성 때 옮긴 `go_port/` 경로를 가리키는 문서가 남아 있었다.

## 한 일

1. **`GOWORK=off` 안내 정리** — 워크스페이스 안에서는 그냥 `go build/vet/test`, `GOWORK=off`는 워크스페이스 밖 단독 빌드(보드·Ubuntu clone)일 때만.
   - `CLAUDE.md`(Go 개발 환경), `README.md`(빌드 절), `docs/handoff.md`(036 단락).
   - `platforms/mac/build.sh`·`platforms/ambarella/build.sh`의 `GOWORK=off`는 **남기고** 이유를 주석 한 줄로 적었다(빌드 머신에는 상위 go.work가 없다 / 워크스페이스 유무와 상관없이 같은 결과).
2. **깨진 경로 정리** — `grep -rn PyToGo`·`go_port`로 찾아, 지금 쓰는 문서·에이전트만 고쳤다.
   - `tools/golden/README.md`, `docs/test_plan.md`, `.claude/agents/parity-verifier.md`: 골든 경로 `go_port/testdata/` → `testdata/`(생성 스크립트는 036에서 이미 `testdata/`로 쓰고 있었다 — 문서만 낡음).
   - `.claude/agents/go-porter.md`: "Go 코드는 `go_port/`에만" → 저장소 루트 모듈(코어 `internal/`, 플랫폼 차이 `source/`·`backend/`·`sink/`·`platforms/`), `go 1.23` → `go 1.25.0`(GD-092).
   - `docs/pipeline_overview.md`: 이름 "PyToGo" → "AcuSed(구 PyToGo)", 러너 `cmd/acu-sed` → `platforms/<p>`의 `acused`(+ `internal/platform` 실행기)·`cmd/acused-smoke`·`cmd/acused-eval`.
   - `docs/handoff.md`: 깨진 링크 `../go_port/testdata/resample/README.md` → `../testdata/resample/README.md`, 골든 위치 `go_port/testdata/` → `testdata/`.
   - `docs/runbook_integration.md`: 명령이 036 이전 형식(`cd go_port`, `cmd/acu-sed` 플래그)이라 맨 위에 주의 한 단락 — 단계·판정 기준은 유효, 현재 빌드·실행은 README·`platforms/<p>/README.md`.
3. **루트 SD-011 반영(문서만)**
   - `docs/handoff.md` 다음 할 일: "CM3(RK3566) 실측" → **개발보드 CM3I(RK3568) → 양산 CM3J(RK3568J)**. 사용자가 CM3I에서 NPU FP16 동작 확인(INT8보다 다소 느림) — **사용자 확인, 수치 미검증**.
   - SEIREN 제품 오디오 입력 = **XVF3800 I2S(ALSA 캡처, 16kHz) + SPI 제어/부팅** → `platforms/rockchip/` 입력 설정과 **XVF 처리 출력 기준 임계값 재보정** 필요(미착수). SD-011 영향 목록의 timebase(`stream_ts`) 재정의도 미착수로 적었다.
   - `platforms/rockchip/README.md`에 같은 내용(개발보드·양산 모듈, SPI는 go-xvf3800 몫, 임계값 재보정) 보탬.
   - handoff의 번호 안내 갱신: GD 다음 번호 GD-098(이전 표기 GD-093은 낡았음), history 다음 038, and_gate 연결은 038 이후 번호.

## 변경 파일

`CLAUDE.md` · `README.md` · `platforms/mac/build.sh` · `platforms/ambarella/build.sh` · `platforms/rockchip/README.md` ·
`tools/golden/README.md` · `.claude/agents/go-porter.md` · `.claude/agents/parity-verifier.md` ·
`docs/test_plan.md` · `docs/pipeline_overview.md` · `docs/runbook_integration.md` · `docs/handoff.md` · `docs/impl_history.md` · `docs/history/037_rename_followup.md`(이 문서)

## 고치지 않은 것 (의도)

- **과거 기록**: `docs/history/**`, `docs/prompts/**`(실행 당시 프롬프트), `docs/HandOff_2026-07-23.md`, `docs/thought/**`, `docs/validation_phase1.md`, `docs/Review_Improve.md`, `docs/decisions.md`의 과거 GD 본문, `docs/impl_history.md`의 옛 항목 — 당시 경로(`PyToGo/…`, `go_port/…`)가 그대로 남아 있고 고쳐 쓰지 않는다. "(구 PyToGo)" 표기도 그대로.
- `docs/go_port_README.md`: 036에서 이미 superseded 표시.
- `.claude/settings.json`: 옛 절대 경로(`…/PyToGo/…`)를 담은 허용 항목이 몇 줄 있다 — 권한 설정이고 동작 영향이 없어 036과 같은 이유로 두었다(지워도 무방).
- 루트의 미추적 `acu-run.sh`(옛 `go_port` 경로 전제)·`test_16k_smoke.wav` — git 밖, 더 쓰지 않는다(036과 동일).

## 검증

```
게이트(변경 전·후, GOWORK=off 없이 — go env GOWORK = Acuris/SED/go.work):
  go build ./... && go vet ./... && go test ./...  → green (테스트 있는 패키지 전부 ok)
bash -n platforms/mac/build.sh · platforms/ambarella/build.sh → 문법 OK
```

## 결정

- 새 GD 없음. 근거: 루트 SD-011·SD-012(`../../Docs/decisions.md`), 이 저장소 GD-094~097.

## 교차 영향 (루트 총괄)

- 루트 문서·계약 변경 요청 없음. 참고: 루트 SD-012 영향 목록의 "AcuSed 안의 `GOWORK=off` 안내 정리"가 이 작업으로 끝났다.
- 로컬 Claude 메모리 경로는 이미 새 폴더(`-Users-steve-Projects-Acuris-SED-AcuSed`) 기준으로 동작 중.

## 다음 할 일 (사용자 선택 대기)

- CPRO 오디오 스트림 회신 대응(`IpncSource` PCM16) / CPRO 플러그인 SDK(C) 연동 구조.
- CCTV 보드 장시간 RSS 확인(`/tmp/siren_rss.log`), 부팅 자동 시작 여부.
- Scream and_gate detect 연결(신규 설계 — 계약 승인 필요), 027 후속 음악 오탐 측정.
- `platforms/rockchip/` + CM3I 실측(하드웨어 필요), 이후 RKNN fp16(맨 마지막).
