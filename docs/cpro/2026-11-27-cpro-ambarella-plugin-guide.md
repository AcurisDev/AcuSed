# CPRO Ambarella CCTV SED 플러그인 — 구현·빌드·패키징 정리

- 작성일: 2026-11-27 (같은 날 041 패키징 반영)
- 상태: active (acuris_sed 0.1.0 동작, 0.1.1(원음 듣기) 설치 대기 — 결과 출력(compass_event)·장시간 확인 남음)
- 범위: CPRO CCTV 카메라(Ambarella CV72)에 AcuSed를 **카메라 플러그인**으로 올리는 일
- 관련: [GD-093](../decisions.md)(ipnc 8k 입력) · [GD-099](../decisions.md)(Compass SDK 연동) · history [033](../history/033_cctv_board_bundle.md)·[034](../history/034_cctv_ipnc_audio.md)·[035](../history/035_live_memory_leak.md)·[039](../history/039_compass_audio_source.md) · 보드 조사 [2026-11-02](2026-11-02-cpro-board-system-survey.md) · 시험 보고 [acuris-sed-test-report](acuris-sed-test-report.md)

## 1. 요약

- **목표**: 카메라 펌웨어를 새로 빌드하는 것이 아니다. **CPRO 플러그인 정책에 따라 마이크 오디오를 받고, AcuSed(SED)를 서명된 플러그인 패키지(`.enc`)로 카메라에 설치하는 것**이 목표다.
- **경과**:
  - 처음에는 카메라 앱(ipnc)이 플러그인에 주는 TCP 오디오(G.711 µ-law 8 kHz)로 동작시켰다.
  - 그런데 인식률이 개발보드 대비 약 30% 수준으로 떨어졌다(034).
  - 그래서 CPRO에 원음 PCM을 요청했고, CPRO가 **플러그인 SDK v1.3.0(Compass, libcompass 1.3)**으로 응답했다. 이 SDK의 `compass_audio`가 **PCM 16 kHz**를 준다.
- **지금 상태(2026-11-27)**:

| 단계 | 상태 |
|---|---|
| Compass 오디오 입력(`platforms/ambarella/compass/`) | ✅ 구현·단위 시험·cv72 크로스 빌드 |
| 서명 인증서(vendor ID 1001) | ✅ 수령·체인 검증 |
| 보드에서 실제 오디오 수신 | ✅ 플러그인으로 동작, 8090에서 **8k G.711보다 인식 품질이 확실히 좋음**(사용자 확인) → GD-093 Superseded. 로그 첫 청크 줄(캡처 속도·입력)·수치 비교는 기록 전 |
| 결과 출력(카메라 이벤트 `compass_event`) | ⬜ 미착수(이벤트 단위 결정 필요) |
| 플러그인 패키징(`.enc`) | ✅ `plugin-acuris_sed-V0.1.0-20261127.enc`(26 MB) 서명·검증 → **CCTV 제품 보드에 설치, `running`(사용자 확인 "동작 잘함")** |

## 2. 개발 환경

빌드 머신은 WSL Ubuntu PC다. 사용자는 맥에서 작업하고, 맥의 파일은 이 PC에서 직접 읽을 수 없다.

| 경로 | 내용 |
|---|---|
| `/home/dev/project/cpro/` | CPRO 자료 루트(`INSTALLATION.txt`, `env.sh`) |
| `cpro/AcuSed/` | 이 저장소 |
| `cpro/plugin/plugin-sdk-example_v1.3.0_20261117/plugin-sdk-example/` | **플러그인 SDK**: Compass 헤더·`libcompass.so.1`, 예제 앱, `install/`(패키지 틀·서명 도구) |
| `cpro/plugin/vendor_kit/` | 서명 키 생성 도구. `enc2_keys/`에 `vendor.key`(비밀)·`vendor.csr`·`vendor.crt`가 있다. **git 금지** |
| `cpro/certs/vendor.crt` | CPRO가 발급한 인증서 원본 |
| `cpro/toolchains/cortex-a76-2025.02-gcc14.2-linux5.15/` | cv72 크로스 툴체인(gcc 14.2). SDK 문서는 `/usr/local/…`에 있다고 가정한다 |
| `cpro/ambarella/`, `cpro/cooper_linux_sdk_2.5.2/` | 펌웨어 SDK 전체. **플러그인 작업에는 필요 없다** |

- **Go**: 1.27.4(`/usr/local/bin/go`). go.mod 지시어는 1.25.0이다.
- **인증서**: `CN=acuris, serialNumber=1001(vendor ID), O=Acuris,Co.Ltd`, 만료 9999년. 공개키는 우리 `vendor.csr`과 같고, SDK의 `install/protect/root.crt`·`inter.crt`로 `openssl verify`하면 OK가 나온다.
- **보드**:
  - CCTV 제품 보드 `root@192.168.100.187`: 비밀번호 로그인, glibc 2.42, 쓰기 가능한 곳은 `/mnt/plugin`(약 660 MB).
  - 개발보드 `ssh cpro`(192.168.100.188).

## 3. Compass(플러그인 SDK) 요점

Compass는 C API다. 서비스마다 백그라운드에서 ipnc에 연결하고, 끊기면 스스로 다시 연결한다.

| 서비스 | 용도 | AcuSed에서 |
|---|---|---|
| `compass_audio` | 마이크 PCM(8/16/48 kHz S16LE)·G.711·AAC 수신 | **입력(구현함)** |
| `compass_event` | 카메라 Event Rules의 user event(1~16). 동작은 녹화·릴레이·메일·HTTP | 결과 출력 후보 |
| `compass_meta` | ONVIF 메타데이터(RTSP 메타 트랙, XML) | 선택 |
| `compass_osd` | 영상 위 그리기(글자·도형) | 선택(데모용 표시) |
| `compass_config` | 카메라 설정 읽기·변경 알림 | 선택 |
| `compass_video`·`compass_stream`·`compass_audio_out` | 영상 프레임·인코딩 스트림·스피커 | 지금은 안 씀 |

**공통 규칙**(`compass.h`):
- 반환값은 `COMPASS_OK(0)` 또는 음수 `COMPASS_E_*`다.
- 모든 struct는 `struct_size`부터 채운다.
- 핸들은 여러 스레드에서 써도 된다. 단 **close한 핸들은 다시 부르면 안 된다**.
- **라이브러리 스레드는 모든 시그널을 막는다.** 시그널 처리기는 앱 스레드에서 돈다.

**`compass_audio` 동작**:
- `open(opts)`는 기다리지 않고 바로 돌아온다. 연결은 뒤에서 한다. 이어서 `acquire(timeout)` → `release` → `close` 순서로 쓴다.
- 청크는 **100 ms 단위**다(16 kHz면 1600 frames). 순서대로 오고 기다려 주지 않는다. 플러그인이 늦으면 오래된 청크부터 버려지고, 다음 청크에 `COMPASS_AUDIO_GAP` 플래그가 붙으며 `seq`가 건너뛴다.
- 속도는 카메라 캡처 속도이거나 그것을 나누어떨어지게 하는 낮은 속도만 받을 수 있다. 카메라는 올려 주지 않는다. 다른 속도를 요청하면 `REFUSED`다.
- 카메라 오디오 설정을 저장하면 캡처가 다시 시작된다. 그동안 `SUSPENDED`가 오고, 끝나면 새 `generation`이 된다.
- 입력 선택·게인·코덱은 카메라 웹 설정이 정한다. 플러그인은 바꿀 수 없다.
- 오디오 핸들은 **모든 플러그인을 합쳐 16개**까지다.

**`compass_event` 동작**:
- 이벤트를 등록(`register`)하면 카메라 user event 번호를 받는다. 이 번호(1~16)는 **모든 플러그인이 나눠 쓴다**.
- 이벤트는 `info.dat`의 `<userevent>`에도 선언해야 Event Rules 화면에 나온다.
- 상태는 `BEGIN`·`UPDATE`·`END`·`PULSE`로 보낸다.

## 4. AcuSed 구현 (2026-11-27, history 039)

### 4.1 방식 — cgo 한 바이너리 (GD-099)

Go 실행 파일 하나가 `libcompass.so.1`을 직접 링크한다. C를 부르는 코드는 최소로 줄이고, 판단 로직은 모두 순수 Go로 짰다.

C로 작은 중계 프로그램을 따로 두는 방식도 검토했지만 기각했다. 프로세스가 둘이 되고, 둘 사이 통신 규약과 재시작 순서, C 코드 유지보수가 늘어나기 때문이다. cgo 방식이 맞는 근거는 다음과 같다.
- pull 방식이라 C가 Go를 부르는 콜백이 없다.
- 라이브러리 스레드가 시그널을 막으므로 Go 런타임의 SIGTERM 처리와 부딪히지 않는다.
- 청크는 100 ms마다 3.2 KB만 복사하면 된다.

```
compass_audio (PCM 16k S16LE mono, 100 ms)
  └ client_cgo.go   open · acquire → Go 메모리로 복사 → release · get_info · close   [-tags compass]
     └ stream.go    audio.Capture(16k mono float32, stream_ts) · seq 건너뜀 → 무음 채움 · generation 변경 → 리셋
        └ source.go  acused.Source + ErrSource · 루프 goroutine이 핸들 수명 관리 · 대기/재시도 규칙
           └ AcuSed 엔진(변경 없음) → 콘솔/웹/JSONL … (compass_event는 다음 단계)
```

### 4.2 파일

| 파일 | 역할 |
|---|---|
| `platforms/ambarella/compass/compass.go` | SDK 상수(Go 사본), `Error`, `chunk`·`client`·`opener` 추상화 |
| `…/stream.go` | 청크 → 엔진 블록. 무음 채움·리셋·통계를 담당한다(순수 Go) |
| `…/source.go` | `Source`. Start·Stop·Err, 대기·재시도·REFUSED 대체를 담당한다(순수 Go) |
| `…/client_cgo.go` | `//go:build compass && cgo`. C 호출은 여기에만 있다. 컴파일할 때 헤더 값과 Go 상수가 같은지 검사한다 |
| `…/client_stub.go` | 태그 없는 빌드용이다. Start하면 "compass 없이 빌드됨" 오류를 낸다 |
| `…/include/` | SDK v1.3.0 헤더 원본(`compass.h`, `compass_audio.h`) |
| `…/source_test.go` | 가짜 client로 시험 11개 |
| `internal/audio/capture.go` | `audio.Capture`. LiveSource·IpncSource와 같은 적응·게인·`stream_ts` 규칙을 공개한다 |
| `internal/platform/config.go` | `audio.source: compass`, `audio.compass{rate, mono, queue}` |
| `platforms/ambarella/main.go` | `case "compass"`. 플러그인 이름은 환경변수 `PLUGIN_NAME`에서 읽는다 |
| `platforms/ambarella/assets/lib/libcompass.so(.1)` | git 제외 자산(ASSETS.md, md5 `66ce0d05…`) |

### 4.3 입력 계약

| 상황 | 처리 |
|---|---|
| 정상 | `rate` 16000, `mono` mix로 받는다. 엔진 속도와 같아 리샘플 없이 `int16/32768`로 넘긴다. `stream_ts`는 출력 샘플 수를 센다(GD-026) |
| 청크가 빠짐(seq 건너뜀) | 빠진 만큼 **무음**을 채워 실제 시간과 맞춘다. 최대 3초(SDK 기본 큐 길이)까지만 채운다. GAP 플래그는 통계로만 쓴다 |
| generation·속도·채널 변경 | 적응기만 새로 만들고 무음은 넣지 않는다(재접속과 같은 취급, GD-028) |
| `REFUSED` | rate 0(카메라 캡처 속도)으로 다시 연다. 16k 변환은 엔진 쪽 적응기가 한다. 이후 Start에도 유지한다 |
| `NOT_CONNECTED`·`SUSPENDED`·`TIMEOUT` | 기다린다. 라이브러리가 다시 연결한다 |
| 첫 청크가 5초 안에 없음, 또는 오다가 3초 끊김 | `Err()` → 엔진 재시도 경로(AUDIO_ERROR·backoff·Start 재호출) |
| `VERSION`·`INVAL` | 즉시 `Err()`(펌웨어와 SDK가 맞지 않음) |
| Stop | 신호만 준다. 루프가 acquire 대기(200 ms) 안에 스스로 close한다(close한 핸들 재호출 금지 규칙 때문) |

### 4.4 빌드

```bash
cd /home/dev/project/cpro/AcuSed
TOOLCHAIN=/home/dev/project/cpro/toolchains/cortex-a76-2025.02-gcc14.2-linux5.15 \
  platforms/ambarella/build.sh          # → platforms/ambarella/dist/bin/acused
# 기본 태그 'onnx live zmq compass'. compass 없이: TAGS='onnx live zmq'
```

- 결과물: ELF aarch64, 9.0 MB(041부터 `-s -w`, 그 전 13.5 MB). 의존(NEEDED)은 `libcompass.so.1`·`libresolv.so.2`·`libm.so.6`·`libc.so.6`이고, 요구 glibc는 2.34 이하다.
- rpath는 `$ORIGIN/lib:$ORIGIN/assets/lib:$ORIGIN/../lib`이다. 지금의 묶음(`assets/lib`)과 플러그인 패키지(`bin/` → `../lib`) 둘 다에서 라이브러리를 찾는다.
- ORT(`libonnxruntime.so.1.25.1`)는 링크하지 않는다. 실행할 때 `backend.ort_library` 경로로 연다.
- 게이트: 태그 없는 `go build/vet/test ./...`는 CGO 없이 통과한다. arm64 태그 빌드는 cv72 gcc로 `go vet -tags 'onnx live zmq compass'`가 통과한다.

### 4.5 설정 (`platforms/ambarella/config.yaml`)

```yaml
audio:
  source: compass       # 제품 보드 기본(2026-11-27 확인). ipnc(8k)는 대체 경로
  compass:
    rate: 16000         # 16000 | 8000 | 48000 | 0(카메라 캡처 속도)
    mono: mix           # mix | left | off
    queue: 0            # 0 = 32청크(3.2초), 최대 256
```

시험할 때는 `acused --config config.yaml --source compass`로 덮어쓴다.

## 5. 패키징 규칙 (SDK·보드에서 확인한 것)

### 5.1 설치·시작 흐름 (펌웨어가 정함)

1. 카메라 웹 **Setup > System > Plugin**에서 `.enc`를 올린다. 카메라는 ENC2 서명을 검증한다(제조사 root → intermediate → 우리 `vendor.crt`).
2. 압축을 `/firmware/plugin/`에 풀고 `setup.sh`를 실행한다.
3. `setup.sh`는 **`pre_startup.sh`, `post_startup.sh`, `bin`, `lib`, `libs`, `script`, `web`만** `/mnt/plugin/<PLUGIN_NAME>/`으로 복사한다. 업데이트일 때는 기존 폴더를 지우고 새로 복사한다. 이 목록 밖의 파일은 설치되지 않는다.
4. 설치가 끝나면 `pre_startup.sh`(logs 폴더 생성, uninstall 복사, 웹 링크 생성)와 `make_plugin_info.sh`를 실행하고, lighttpd를 재시작한다(ipnc가 다시 띄운다).
5. 부팅 흐름은 `S90ipnc` → `preStartPlugin.sh` → 각 플러그인 `pre_startup.sh` → ipnc 준비 → `postStartPlugin.sh` → 각 플러그인 `post_startup.sh start booting` 순서다(보드 조사 §6).
6. `post_startup.sh`는 **`web/info.dat`의 `<status>`가 `running`일 때만** `script/startapp.sh`를 실행한다. 즉 웹에서 시작해 둔 플러그인만 부팅 때 자동으로 시작된다. `booting`이면 20초 기다린 뒤 시작한다.
7. `startapp.sh start|stop|restart`:
   - 시작: `start-stop-daemon --background --pidfile /var/run/<APPNAME>.pid`로 `bin/<APPNAME>`을 띄우고, `<status>`를 running으로 바꾼다.
   - 정지: SIGTERM을 보내고(재시도 5초), stopped로 바꾼다.
   - 앱은 SIGTERM을 받으면 graceful하게 끝나야 한다. AcuSed는 context 전파로 이미 이렇게 동작한다.
8. 제거는 `/tmp/plugin/<name>/uninstall.sh`가 한다(정지 → 폴더 삭제).

### 5.2 지켜야 할 것

| 항목 | 규칙 |
|---|---|
| 이름 `PLUGIN_NAME` | 소문자·숫자·`_`·`-`, 63자 이하. 설치 폴더 이름이자 웹 메뉴 이름. 한 번 설치하면 바꾸기 어렵다 |
| `APPNAME` | `bin/` 안의 실행 파일 이름. `pidof`로 찾는다 |
| 버전 | `web/info.dat`의 `<version>`. 패키지 파일 이름도 여기서 만든다 |
| 패키지 파일 | `plugin-<PLUGIN_NAME>-V<version>-<YYYYMMDD>.enc` |
| 쓰기 위치 | 앱 폴더 `/mnt/plugin/<name>/`(업데이트하면 지워짐), 로그 `/mnt/plugin/<name>/logs/`, 오래 남길 설정 `/mnt/plugin/.config/<name>/`, 임시는 `/tmp`(RAM) |
| 라이브러리 | 앱 전용은 패키지 `lib/`(rpath `$ORIGIN/../lib`). EazyAI 등은 카메라 `/usr/lib` |
| 웹 탭 | `web/www/`가 `/root/web/cgi-bin/admin/<name>`으로 링크된다(CGI). 탭 목록은 `info.dat <basefwmenu><subitem>` |
| 이벤트 | `info.dat <userevent><eventname>/<eventid>` 선언 + 앱에서 `compass_event_register` |
| 칩 확인 | 카메라는 칩셋과 버전을 확인하지 않는다. 대상 카메라에서 직접 시험해야 한다 |

### 5.3 서명·검증

- **키**: `vendor.key`(passphrase로 보호)와 `vendor.crt`가 `cpro/plugin/vendor_kit/enc2_keys/`에 있다. **절대 커밋하거나 외부로 보내지 않는다.**
- **서명**: SDK `install/enc2_sign.sh <in.bin> <out.enc> <name> <version> <chipset>`. passphrase를 직접 입력해야 한다. 키 위치는 `ENC2_KEY_DIR`로 지정한다.
- **확인**: `install/protect/enc2_verify -r protect/root.crt _package/<file>.enc`를 실행해 `OK vendor 1001 (acuris)`가 나와야 한다.
- 카메라에 올렸다가 "decode" 단계에서 실패하면 `vendor_kit/README.md` §5의 표를 본다(인증서·서명·seal key 불일치 등).

### 5.4 AcuSed 패키지 (041에서 구현, GD-100)

결정(2026-11-27 사용자): 이름 **`acuris_sed`**, 첫 버전 **0.1.0**, 8090 웹 모니터 **켬**(시험용).

SDK 예제의 `make_plugin.sh`는 CMake 빌드와 묶여 있다. 그래서 **빌드는 `build.sh`가 하고, 폴더 구성·tar·서명만 SDK 방식을 따른다** → `platforms/ambarella/make_plugin.sh`.

```
/mnt/plugin/<PLUGIN_NAME>/
├── bin/acused              실행 파일 (APPNAME=acused)
├── bin/config.yaml         source: compass
├── bin/rules/*.yaml        판정 규칙 4개
├── bin/models/…            모델 5개 (~17 MB) — 모델은 bin/에 둔다(SDK 예제 관례, 복사 목록 안)
├── lib/libcompass.so.1, lib/libonnxruntime.so.1.25.1 (~18 MB)
├── script/startapp.sh      --config 전달 + 8090 방화벽 열기(나머지는 SDK 원본)
├── script/uninstall.sh · logbackup.sh · factory_reset.sh
├── web/info.dat · pluginlang.json (· www/ 상태 탭은 나중에)
└── pre_startup.sh · post_startup.sh · setup.sh
```

- 만든 것:
  - `platforms/ambarella/plugin/`: SDK `default_plugin` 틀 복사. **그대로** `setup.sh`·`pre/post_startup.sh`·`script/uninstall·logbackup·factory_reset.sh`. **고침** `plugin.conf`·`web/info.dat`(버전·설명, 웹 메뉴·이벤트 없음)·`web/pluginlang.json`·`script/startapp.sh`(`ARGS="--config bin/config.yaml"` + `open_web_port`).
  - `platforms/ambarella/config-plugin.yaml` → 패키지 `bin/config.yaml`(source compass, 경로는 bin/ 기준, `log_file: ../logs/acused.log`).
  - `platforms/ambarella/make_plugin.sh`: `build.sh` → `_stage/<이름>/`에 모음 → `@PLUGIN_NAME@`·`@APPNAME@` 치환 → `tar czf …bin` → SDK `enc2_sign.sh` → `enc2_verify`. `NOSIGN=1`이면 `.bin`까지.
  - 로그: 앱이 `output.log_file`로 직접 쓴다(5MB 넘으면 `.1`로 회전) — `start-stop-daemon --background`가 표준 출력을 버리기 때문. 그래서 `startapp.sh`는 원본에 가깝게 유지.
  - 결과 위치: `platforms/ambarella/dist/plugin/`(git 제외). `_stage/acuris_sed/`가 카메라에 설치될 모습.
- 크기: 실행 파일 9.0 MB(`-s -w`), 모델 약 17 MB, ORT 18 MB → 압축 후 약 25 MB로 예상한다. 카메라 업로드 크기 제한은 문서에 없어 보드에서 확인해야 한다.
- `info.dat`에서 웹 메뉴(`showingmenu no`)와 `<userevent>`를 뺐다. 카메라가 이런 info.dat를 문제없이 받는지는 보드에서 확인해야 한다(미검증).
- 시험 전 주의: 예전 `run.sh` 설치본(`/mnt/plugin/acuris/acused`)이 돌고 있으면 먼저 멈춘다. 같은 실행 파일 이름(`pidof acused`)과 같은 포트(8090)를 쓴다.
- 패키지를 만들려면 모델과 ORT 자산이 이 PC의 `platforms/ambarella/assets/`에 있어야 한다. 지금은 맥에만 있다(ASSETS.md).

## 5.5 게인과 원음 듣기 (2026-11-30, history 042·044)

- **SDK로는 마이크 게인을 바꿀 수 없고, 카메라 웹에도 마이크 볼륨이 없다**(사용자 확인 2026-11-30). `compass_audio`는 받기만 하고(헤더: gain은 카메라 설정), `compass_config`는 읽기 전용이며 오디오 항목이 없다. 남은 방법은 AcuSed `audio.gain`(받은 뒤 소프트웨어 배율)뿐이다. 하드웨어 게인이 필요하면 CPRO에 요청해야 한다.
- **게인 단계(GD-102)**: compass 원음은 조용할 때 -61, 보통 목소리 -51 dBFS로 개발보드보다 15 dB 작다. 그래서 플러그인 설정은 `gain: 10`, `highpass_hz: 80`, `limiter: true`로 둔다. 소프트웨어 게인은 신호 대비 잡음 비율을 좋게 하지 못한다. 대신 게인이 **새로 더하는** 손해를 막는다: 게인 전 80 Hz 고역통과로 바닥 잡음의 절반쯤 되는 직류·저역 웅웅거림을 걷어 내고(실측 조용할 때 -41 → -46 dBFS, 목소리 피크는 그대로. 모델은 125 Hz부터 본다), 게인 뒤 하드 클리핑 대신 피크 리미터(-1 dBFS)로 큰 소리가 찌그러지지 않게 한다. 잡음 제거(NS)는 넣지 않는다 — SED는 음성이 아닌 소리가 대상이라 이벤트까지 지운다. `detect.yaml` level_gate가 원음 RMS -35 dBFS 아래 점수를 비례해서 깎고 -55 dBFS 아래에서는 감지를 시작하지 않으므로, 입력이 작으면 `audio.gain`이 효과가 있다(정규화는 모델 입력 사본만 키운다).
- **원음 듣기(GD-101)**: `output.web.live_audio: true`면 8090 화면에 "원음 듣기" 패널이 생긴다. Play를 누르면 SDK가 준 PCM을 **받은 그대로**(게인 전) `/audio` WebSocket으로 받아 재생하고, 샘플레이트·채널·청크 크기·kbps·빠짐·원음 RMS/피크를 보여 준다. 마이크가 그대로 네트워크로 나가는 경로라 기본은 꺼져 있고, 시험 패키지(0.1.1)에서만 켰다. 제품 배포 전에 끈다.

## 6. 남은 일 · 정할 것

1. ~~보드 확인~~ 완료(2026-11-27, 플러그인 동작·품질 향상 확인, GD-093 Superseded, 기본값 compass). 남은 것: 로그 첫 청크 줄 기록, 16k vs 8k 수치 비교, 재부팅 자동 시작, 장시간 메모리.
2. **실제 패키지 만들기**: 맥의 모델·ORT 자산을 이 PC `platforms/ambarella/assets/`로 복사 → `make_plugin.sh` 실행(passphrase 입력) → 카메라에 올려 설치·시작·로그·8090 모니터 확인. 제품 배포 전에는 8090을 끈다(`output.web.addr: ""`, `startapp.sh` `WEB_PORT=`).
3. **결과 출력**: `compass_event` 단위를 정해야 한다. 제안은 위험 종류별 5~6개(비명·총성·유리 깨짐·사이렌/경보·차량 사고)에 "all"을 더하는 것이고, 대안은 위험 등급별이다. 상태 JSON을 만들어 플러그인 웹 탭이 보게 한다.
4. 선택: `compass_osd`로 영상에 감지 문구 표시, `compass_meta` ONVIF 메타데이터.
5. NPU(CVflow)는 다음 문제다(사용자 결정, GD-087).

## 7. 참고

- SDK 안내: `plugin/README.md`, `plugin/vendor_kit/README.md`, `plugin-sdk-example/README.md`(§7 오디오 예제)
- 헤더: `plugin-sdk-example/libs/include/compass/*.h`
- 패키지 틀: `plugin-sdk-example/install/default_plugin/`(`plugin.conf`, `setup.sh`, `pre/post_startup.sh`, `script/*.sh`, `web/info.dat`)
- 오디오 예제 앱: `plugin-sdk-example/src/example/audio.c`
- 저장소: `platforms/ambarella/README.md`, `ASSETS.md`, `docs/history/039_compass_audio_source.md`
