# 041 — CCTV 카메라 플러그인 패키지(.enc) 만들기: acuris_sed

> 실행: 2026-11-27. 프롬프트 파일 없이 대화에서 진행. [GD-100](../decisions.md). 하드웨어 미사용.
> 앞 작업: [history/039](039_compass_audio_source.md)(Compass 입력)·[040](040_cpro_plugin_guide_doc.md)(정리 문서).

## 배경

- 카메라는 서명된 `.enc` 패키지만 설치한다. 설치 흐름·복사 목록·자동 시작 조건은 펌웨어가 정한다(정리 문서 [§5](../cpro/2026-11-27-cpro-ambarella-plugin-guide.md)).
- 사용자 결정(2026-11-27): 이름 **`acuris_sed`**, 첫 버전 **0.1.0**, 8090 웹 모니터 **켬**. 스크립트는 "SDK 것을 그대로 복사해서 쓰는" 방향 확인.

## 한 일

1. **틀 `platforms/ambarella/plugin/`** — SDK v1.3.0 `install/default_plugin` 복사(예제용 `bin/label_coco_80.txt`·`lib|libs|bin/README.txt`·예제 웹 탭은 제외).
   - 그대로: `setup.sh`, `pre_startup.sh`, `post_startup.sh`, `script/uninstall.sh`·`logbackup.sh`·`factory_reset.sh`, `web/plugin_cgi.conf`·`plugin_web.conf`.
   - 고침: `plugin.conf`(`PLUGIN_NAME=acuris_sed`, `APPNAME=acused`), `web/info.dat`(버전 0.1.0·설명, 웹 메뉴 `showingmenu no`·서브메뉴 없음, `<userevent>` 없음), `web/pluginlang.json`(Acuris SED / Acuris 음향 감지), `script/startapp.sh`(원본 대비 두 가지만: `ARGS="--config ${APP_DIR}/config.yaml"`, 시작 때 `open_web_port`로 8090 ACCEPT).
   - 권한: 스크립트 755, 나머지 644(SDK 원본은 777).
2. **`platforms/ambarella/config-plugin.yaml`** → 패키지 `bin/config.yaml`. source compass(16k·mix), 경로는 bin/ 기준(`models/…`, `../lib/libonnxruntime.so.1.25.1`, `rules`), 발화 WAV `/tmp/acuris_sed_segs`, `log_file: ../logs/acused.log`, 웹 `:8090`.
3. **로그 파일** — `internal/platform/logfile.go`: `output.log_file` + `output.log_max_mb`(기본 5). 넘으면 `path → path.1`(이전 .1 삭제) 후 새로 연다. 재시작하면 이어 쓴다. `Run`이 `log.SetOutput`으로 바꾼다(콘솔 이벤트 줄·시작 로그·compass 로그 모두 `log` 패키지라 전부 파일로). 시험 `logfile_test.go` 2개.
4. **`platforms/ambarella/make_plugin.sh`** — 이름·버전 검사(SDK와 같은 규칙) → 자산 확인(모델 5·ORT·libcompass) → `build.sh`(또는 `BIN=`) → `dist/plugin/_stage/<이름>/`에 틀+실행 파일+설정+규칙+모델+lib → `BUILD_INFO`·`MANIFEST.md5` → `@PLUGIN_NAME@`/`@APPNAME@` 치환(텍스트 파일만) → `tar czf plugin-<이름>-V<버전>-<날짜>.bin`(폴더 안 내용을 맨 위에, SDK와 같게) → SDK `install/enc2_sign.sh`(SDK 폴더에서 실행, `ENC2_KEY_DIR`) → `enc2_verify`. `NOSIGN=1`이면 `.bin`까지. 환경변수 `SDK_DIR`·`ENC2_KEY_DIR`·`ASSETS`·`BIN`.
5. **`build.sh`**: `-ldflags '-s -w …'` 추가 — 실행 파일 13.5 MB → **9.0 MB**(Go 스택 트레이스는 유지).
6. 문서: `platforms/ambarella/README.md`(플러그인 패키지 절), 정리 문서 §1·§4.4·§5.4·§6 갱신.

## 검증

```
go build ./... && go vet ./... && go test -count=1 ./...                 → 전부 ok
go test -race -count=1 ./internal/platform/                              → ok (logfile_test 포함)
go run ./platforms/ambarella --config platforms/ambarella/config-plugin.yaml --print-config   → 로드 OK
bash -n platforms/ambarella/make_plugin.sh                               → OK
NOSIGN=1 ASSETS=<가짜 자산(scratchpad)> BIN=dist/bin/acused make_plugin.sh
  → plugin-acuris_sed-V0.1.0-20261127.bin (가짜 모델 기준 7.2M)
     tar 목록: bin/{acused,config.yaml,rules/4,models/5,BUILD_INFO,MANIFEST.md5} lib/{libcompass.so.1,libonnxruntime…}
               script/4 web/{info.dat,pluginlang.json,plugin_cgi.conf,plugin_web.conf} pre/post_startup.sh setup.sh plugin.conf
     @PLUGIN_NAME@/@APPNAME@ 남은 것 없음, startapp.sh: PLUGIN_NAME=acuris_sed · ARGS=--config · WEB_PORT=8090
  → 가짜 자산이 든 시험 결과물은 지웠다(dist/plugin 삭제)
build.sh(-s -w) → 9.0 MB, NEEDED·RPATH 그대로
```

- (같은 날 추가) **실제 패키지 생성·서명 성공**: 사용자가 맥의 자산을 `assets/`로 복사 → md5 7개 전부 ASSETS.md와 일치 →
  `NOSIGN=1 make_plugin.sh`로 `.bin` 26 MB(`MANIFEST.md5` 전 파일 OK, BUILD_INFO commit `b7bb108` clean) →
  사용자가 `BIN=… make_plugin.sh`를 터미널에서 실행·passphrase 입력 →
  **`plugin-acuris_sed-V0.1.0-20261127.enc`(26,862,646 B, md5 `0653701aab7a7d74a1e3a7d95539f5e1`)**,
  `enc2_verify` → `OK vendor 1001 (acuris)` · `manifest {"name":"acuris_sed","version":"0.1.0","chipset":"cv72","build_date":"20261127"}`(독립 재검증도 OK).
  카메라 업로드·설치는 아직.
- (같은 날 추가) **카메라 설치 성공(사용자 확인, 2026-11-27)**: CCTV 제품 보드(192.168.100.187) 웹 Setup > System > PLUG-IN에서
  `.enc` 업로드 → 플러그인 목록 `acuris_sed 0.1.0 running`(옆에 기존 `VCAedge-AI 1.2.17 running`), 저장소 사용 35%.
  사용자: "플러그인 등록 성공. 동작 잘함". 서명·info.dat(웹 메뉴·userevent 없음)·업로드 크기(26 MB)·startapp 기동이 카메라에서 통과했다는 뜻.
  화면의 Information > Description 칸은 비어 보였다(info.dat `<description>` 여러 줄 형식 탓인지 미확인 — 다음 버전에서 한 줄로 시험).
  로그(`logs/acused.log`)의 compass 첫 청크 줄(카메라 캡처 속도·입력)·재부팅 자동 시작은 아직 기록하지 않았다.
- (같은 날 추가) **인식 품질(사용자 확인)**: 8090 모니터로 보니 "확실히 퀄리티가 좋아졌다" — 034의 8k G.711 저하가 compass 16 kHz PCM으로 해결됨(정성 확인, 수치 비교는 아직).
  → **GD-093 Superseded → GD-099**, 묶음 `config.yaml` 기본 `source`를 ipnc → **compass**로(ipnc는 대체 경로로 남김), README 입력 표 갱신.

## 결정

- [GD-100](../decisions.md) — 이름·버전·틀 복사 원칙·구성·로그·서명·8090.

## 알려진 한계

- 카메라 미검증: `info.dat`에서 웹 메뉴·`<userevent>`를 뺀 형태를 카메라(`make_plugin_info.sh`·웹)가 문제없이 받는지, 업로드 크기 제한(약 25 MB 예상), `start-stop-daemon` 기동·SIGTERM 정지, 부팅 자동 시작.
- Go 런타임 panic 출력(표준 에러)은 로그 파일로 가지 않는다(`log` 패키지 출력만 파일). 필요하면 stderr fd 재지정 검토.
- 예전 `run.sh` 설치본(`/mnt/plugin/acuris/acused`)과 같은 실행 파일 이름·포트 → 시험 전 그쪽을 멈춰야 한다.
- 결과를 카메라 이벤트로 내보내는 `compass_event`는 아직 없다(로그·8090 모니터로만 확인).

## 다음 할 일

1. ~~자산 복사 → 서명 패키지~~ 완료(위 검증).
2. ~~카메라 업로드·설치·시작~~ 완료(running). 남은 확인: `/mnt/plugin/acuris_sed/logs/acused.log`의 compass 첫 청크 줄 기록, 8090 모니터 인식 품질(16k PCM vs 예전 8k G.711), 재부팅 자동 시작, 장시간 메모리.
3. `compass_event` 출력(이벤트 단위 결정 후 `info.dat <userevent>`에 선언).
