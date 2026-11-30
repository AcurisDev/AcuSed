# AcuSed — Ambarella CV72 (CCTV SED 플러그인)

- 상태: active
- 갱신: 2026-11-27 (039: compass_audio 입력 · 041: 플러그인 패키지)
- 범위: platforms/ambarella (GD-093, GD-094)

CPRO CCTV 제품 보드에 플러그인으로 올리는 플랫폼이다. 개발보드(ipnc 없음)도 같은 묶음으로 돈다.

| 보드 | 입력 | 설정 파일 |
|---|---|---|
| CCTV 제품 보드(카메라 앱 ipnc가 돈다) | **CPRO 플러그인 SDK `compass_audio`** — PCM 16 kHz(GD-099, `audio.source: compass`, 2026-11-27 보드 확인). 대체 경로: 플러그인 오디오 포트 `127.0.0.1:60001`(G.711 µ-law 8 kHz, `ipnc`). 마이크는 ipnc가 독점 | 플러그인 `config-plugin.yaml` · 묶음 `config.yaml` |
| 개발보드 | ALSA `dmic_gain` 48 kHz 2ch + DMIC Gain 210 고정 | `config-devboard.yaml` |

`run.sh`가 ipnc 실행 여부로 설정 파일을 고른다.

### CPRO 플러그인 SDK(Compass) 연결 — `compass/` (GD-099)

- SDK: `plugin-sdk-example_v1.3.0_20261117`(libcompass 1.3). 헤더는 `compass/include/`(원본 그대로), 라이브러리는 `assets/lib/libcompass.so.1`(git 제외, ASSETS.md).
- cgo 한 바이너리: C를 부르는 곳은 `compass/client_cgo.go`(`-tags compass`)뿐이고, 청크 처리(int16→float32·GAP 무음 채움·generation 리셋·stall·REFUSED 대체)는 순수 Go(`compass/stream.go`, `source.go`) — 보드 없이 `go test ./platforms/ambarella/compass/`.
- 설정 `audio.compass`: `rate`(16000 기본 = 엔진 속도, 리샘플 없음 · 0 = 카메라 캡처 속도) · `mono`(mix | left | off) · `queue`(0 = 3.2초). 플러그인 이름은 환경변수 `PLUGIN_NAME`(플러그인 `startapp.sh`가 넘김, 없으면 `acused`).

## 빌드 (Ubuntu, Ambarella SDK — GD-096)

```bash
git clone git@github.com:AcurisDev/AcuSed.git && cd AcuSed
# 자산을 platforms/ambarella/assets/에 둔다 — ASSETS.md(git에 없음)
# cv72 툴체인(gcc 14.2): SDK 표준 위치 /usr/local/cortex-a76-2025.02-gcc14.2-linux5.15 면 그대로,
# 다른 곳이면 TOOLCHAIN=<폴더> (또는 CC=<…>/aarch64-linux-gnu-gcc)
platforms/ambarella/build.sh                          # → dist/bin/acused (tags 'onnx live zmq compass')
platforms/ambarella/make_bundle.sh                    # → dist/acused/ + dist/acused-<커밋>.tar.gz
```

맥에서는 `ZIG=1 platforms/ambarella/build.sh`(zig 크로스 컴파일, glibc 2.34 기준 — 개발 편의, 039에서 미시도). compass 없이 빌드하려면 `TAGS='onnx live zmq'`.
실행 파일은 rpath(`$ORIGIN/lib:$ORIGIN/assets/lib:$ORIGIN/../lib`)로 `libcompass.so.1`을 찾는다.

## 카메라 플러그인 패키지(.enc) — 제품 방식 (GD-100)

카메라 웹 **Setup > System > Plugin**에 올리는 서명 패키지를 만든다. 규칙·흐름은 `docs/cpro/2026-11-27-cpro-ambarella-plugin-guide.md` §5.

```bash
# 자산(models 5개 · lib/libonnxruntime.so.1.25.1 · lib/libcompass.so.1)을 assets/에 둔다 — ASSETS.md
TOOLCHAIN=<cv72 툴체인> platforms/ambarella/make_plugin.sh      # 빌드 → 모으기 → tar → 서명(passphrase 입력) → 검증
# → platforms/ambarella/dist/plugin/plugin-acuris_sed-V0.1.0-<날짜>.enc
NOSIGN=1 platforms/ambarella/make_plugin.sh                       # 서명 없이 .bin까지(구성 확인)
```

- 틀 `plugin/`: SDK v1.3.0 `install/default_plugin` 복사. 그대로 쓰는 것 — `setup.sh`·`pre/post_startup.sh`·`script/uninstall.sh`·`logbackup.sh`·`factory_reset.sh`. 고친 것 — `plugin.conf`(`PLUGIN_NAME=acuris_sed`, `APPNAME=acused`), `web/info.dat`(버전 0.1.0·설명, 웹 메뉴·이벤트 없음), `web/pluginlang.json`, `script/startapp.sh`(`--config bin/config.yaml` 전달 + 웹 포트 8090 방화벽 열기, 나머지 원본).
- 설치 모습(`dist/plugin/_stage/acuris_sed/` = 카메라 `/mnt/plugin/acuris_sed/`): `bin/acused`·`bin/config.yaml`(= `config-plugin.yaml`, source compass)·`bin/rules/`·`bin/models/`·`bin/BUILD_INFO`·`bin/MANIFEST.md5`, `lib/libcompass.so.1`·`lib/libonnxruntime.so.1.25.1`, `script/`, `web/`, `pre/post_startup.sh`·`setup.sh`. 로그는 `logs/acused.log`(5MB 회전, `output.log_file`).
- 서명: SDK `install/enc2_sign.sh`를 SDK 폴더에서 부른다(`SDK_DIR`, 기본 `<저장소>/../plugin/plugin-sdk-example_v1.3.0_20261117/plugin-sdk-example`). 키 `ENC2_KEY_DIR`(기본 `<저장소>/../plugin/vendor_kit/enc2_keys`) — **커밋 금지**. 확인 `enc2_verify` → `OK vendor 1001 (acuris)`.
- 원음 듣기(GD-101): `config-plugin.yaml`의 `output.web.live_audio: true`(시험 패키지만)면 8090 화면 "원음 듣기"에서 SDK가 준 PCM을 그대로 Play/Stop. 제품 배포 전 false.
- 시작·정지는 카메라 웹(플러그인 페이지)에서. 한 번 시작해 두면 `<status>running`이 되어 부팅 때 자동 시작.
- 시험 전 주의: 예전 `run.sh` 설치본(`/mnt/plugin/acuris/acused`)이 돌고 있으면 먼저 `./run.sh stop` — 같은 이름(`acused`)·같은 포트(8090)라 `pidof`·웹 포트가 겹친다.

## 설치 · 실행 (보드) — 개발용 묶음(run.sh)

```bash
scp platforms/ambarella/dist/acused-<커밋>.tar.gz <보드>:/mnt/plugin/acuris/
# 보드에서
cd /mnt/plugin/acuris && tar xzf acused-<커밋>.tar.gz && cd acused
md5sum -c MANIFEST.md5          # 전송 확인
./run.sh                        # 시작 → 모니터 주소 출력(웹 8090)
./run.sh status | stop | log | fg
```

- 쓰기 가능한 곳은 `/mnt/plugin`(약 660MB) — `/`는 읽기 전용이다. 실행 중인 바이너리는 덮어쓸 수 없으니 먼저 `./run.sh stop`.
- 개발보드 첫 설치 때 한 번: `./run.sh setup-audio`(`/etc/asound.conf` 설치·DMIC Gain 저장). CCTV 제품 보드에서는 하지 않는다(카메라 설정이 다르다).
- CCTV 보드: 웹 8080은 VCA 플러그인이 쓴다 → 8090. `run.sh`가 시작할 때마다 방화벽 ACCEPT를 넣는다(재부팅하면 사라짐). 카메라 웹에는 마이크 볼륨이 없다 — 입력 크기는 `audio.gain`·`highpass_hz`·`limiter`(GD-102)로 맞춘다. ipnc 입력을 쓸 때는 Codec이 G.711 ulaw · 8,000Hz여야 한다(바꾸면 재부팅 전까지 플러그인 오디오가 끊긴다).
- 엔진 설정은 묶음의 `config.yaml`을 고친다. 환경변수는 `PORT`·`NAME`·`CONFIG`뿐.

보드 사실·실험 기록: `docs/history/033`(묶음), `034`(CCTV 보드·ipnc 입력), `035`(메모리), 보드 조사 `docs/cpro/`.
