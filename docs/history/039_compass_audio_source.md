# 039 — CPRO 플러그인 SDK(Compass) 연동 1: compass_audio 입력

> 실행: 2026-11-27. 프롬프트 파일 없이 대화에서 진행. [GD-099](../decisions.md).
> 앞 작업: [history/038](038_repo_module_path.md). 빌드 머신: WSL Ubuntu(`/home/dev/project/cpro`, Go 1.27.4, cv72 툴체인 gcc 14.2). **보드에서는 아직 실행하지 않았다**(하드웨어 미사용).

## 배경

- 이 저장소는 SEIREN 소리 모듈이자 **Ambarella CV72 CCTV(CPRO) 카메라의 SED 플러그인**이다. 펌웨어 전체 빌드가 아니라 **플러그인 정책에 따라 오디오를 받고 SED를 플러그인으로 올리는 것**이 목표(사용자).
- CPRO가 플러그인 SDK를 줬다: `cpro/plugin/plugin-sdk-example_v1.3.0_20261117/`(libcompass 1.3 — compass_video·meta·event·stream·osd·config·**audio**·audio_out) + `cpro/plugin/vendor_kit/`(서명 키 생성). 사용자가 CPRO 발급 인증서 `cpro/certs/vendor.crt`를 받아 왔다.
- 034에서 CPRO에 요청한 "캡처 16k 이상·무압축 PCM16·형식 명시"가 **`compass_audio`로 충족**됐다 — 마이크를 PCM 8/16/48 kHz S16LE 100 ms 청크로 준다(리샘플은 ipnc가, 플러그인은 올려 받지 못함). 기존 ipnc TCP 60001(G.711 8k)은 파열음 인식이 크게 떨어졌던 입력.

## SDK에서 확인한 사실 (`libs/include/compass/`, README)

- `compass_audio_open(opts{want=PCM, sample_rate=0|8000|16000|48000, mono=OFF|LEFT|MIX, queue≤256})` → 비차단, 연결·재연결은 라이브러리가 뒤에서. `acquire(timeout)` / `release` / `close` / `get_info` / `get_stats`.
- 청크 = 100 ms(16k면 1600 frames). 늦으면 오래된 청크부터 버리고 다음 청크에 `COMPASS_AUDIO_GAP`, `seq`가 건너뜀. 카메라 오디오 설정이 바뀌면 `SUSPENDED` 뒤 새 `generation`. `ts_mono_ns` = 첫 샘플 CLOCK_MONOTONIC.
- 오디오 핸들은 **모든 플러그인 합쳐 16개**. 입력·게인·코덱은 카메라 설정(플러그인이 못 바꿈). 요청 속도는 캡처 속도이거나 그것을 나누는 낮은 속도만(올려 주지 않음 → `REFUSED`).
- 공통 규칙(compass.h): 모든 struct는 `struct_size`부터, 핸들은 여러 스레드에서 써도 됨, close 뒤 호출 금지, **라이브러리 스레드는 모든 시그널을 막음**.
- 결과 출력 후보: `compass_event`(카메라 Event Rules의 user event 1~16, `info.dat <userevent>` 선언 필요, 번호를 모든 플러그인이 공유) · `compass_meta`(ONVIF XML 메타데이터) · `compass_osd`(영상 위 그리기).
- 패키지: `install/default_plugin/`(plugin.conf `PLUGIN_NAME`·`APPNAME`, `web/info.dat`, `script/startapp.sh` = start-stop-daemon, 종료는 SIGTERM) → `make_plugin.sh` → `enc2_sign.sh`(vendor.key passphrase) → `install/_package/plugin-<name>-V<ver>-<날짜>.enc` → 카메라 웹 Setup > System > Plugin.
- libcompass.so.1: NEEDED libc.so.6만, 요구 GLIBC ≤ 2.34(보드 glibc 2.42).

## 한 일

1. **빌드 환경 확인**: 사용자가 Go를 1.27.4로 올렸다(go.mod 1.25.0 충족). cv72 툴체인은 `cpro/toolchains/cortex-a76-2025.02-gcc14.2-linux5.15`(SDK CMake는 `/usr/local/…`를 가정 — `build.sh`는 `TOOLCHAIN`으로 받는다).
2. **인증서 확인**: `certs/vendor.crt` 공개키 = 우리 `vendor.csr` 공개키(일치), SDK `protect/root.crt`·`inter.crt` 체인으로 `openssl verify` OK. 주체 `CN=acuris, serialNumber=1001(vendor ID), O=Acuris,Co.Ltd`, 만료 9999년. `vendor_kit/enc2_keys/`(git 밖, key 옆)에 복사 — 패키징 때 `ENC2_KEY_DIR`로 가리킨다.
3. **`platforms/ambarella/compass/`(새 패키지)** — cgo 한 바이너리(GD-099 (A)):
   - `compass.go`: SDK 상수(Go로 옮김 — cgo 파일이 컴파일 때 헤더 값과 같은지 검사), `Error`, `chunk`/`info`/`client`/`opener` 추상화.
   - `stream.go`(순수): 청크 → `audio.Capture` → 16k mono float32 + `stream_ts`. seq 건너뜀 = 무음 채움(최대 `MaxGapFill` 3초), generation·속도·채널 변경 = 적응기 리셋(무음 없음), 새 핸들 = seq 잊기(`stream_ts` 유지). 통계.
   - `source.go`(순수): `Source`(audio.Source + ErrSource). 루프 goroutine이 핸들을 열고 닫음(Stop은 신호만 → 200 ms 안에 루프가 close). 대기 오류는 기다리고 첫 청크 5초·끊김 3초 넘으면 `Err()`, VERSION·INVAL은 즉시, REFUSED는 rate 0으로 다시 열기(이후 Start에도 유지). 첫 청크 때 형식·카메라 캡처 속도·입력 종류를 로그.
   - `client_cgo.go`(`compass && cgo`): `compass_audio_open/acquire/release/get_info/close`만. 청크를 Go 메모리로 복사하고 바로 release. 이름 C 문자열은 close 뒤 해제.
   - `client_stub.go`(`!compass || !cgo`): Start가 "compass 없이 빌드됐다" 오류.
   - `include/compass.h`, `include/compass_audio.h`: SDK v1.3.0 원본 그대로.
   - `source_test.go`: 가짜 client로 11개 — 16k 통과값·`stream_ts` 0.1초 간격, GAP 무음 채움·상한, generation 변경 리셋(48k 리샘플), 스테레오 다운믹스, 첫 청크 없음·끊김 Err, REFUSED 대체·유지, VERSION 즉시 Err, Stop→Start 타임라인 유지·이중 Start/Stop, 설정 검증, 스텁 빌드.
4. **`internal/audio/capture.go`**: `audio.Capture`(captureCore 공개판 — `NewCapture`·`Reset`·`FeedInt16`·`StreamTS`). 플랫폼 전용 입력이 LiveSource·IpncSource와 같은 적응·게인·`stream_ts` 규칙을 쓰게. 기존 동작 변경 없음.
5. **`internal/platform`**: `audio.source: compass` + `audio.compass{rate, mono, queue}`(기본 16000·mix·0), 검증·`--source` 도움말·시작 로그(`describeSource`).
6. **`platforms/ambarella/main.go`**: `case "compass"` → `compass.New`(이름 = 환경변수 `PLUGIN_NAME`, 없으면 `acused`).
7. **`build.sh`**: 기본 태그에 `compass`, CC를 안 주면 `TOOLCHAIN`(기본 SDK 표준 위치)에서 찾기, `assets/lib/libcompass.so` 확인, rpath `$ORIGIN/lib:$ORIGIN/assets/lib:$ORIGIN/../lib`, zig 대상 glibc 2.27 → **2.34**(libcompass 요구). `TAGS`로 바꿀 수 있음.
8. **`make_bundle.sh`**: 자산 확인 목록에 `lib/libcompass.so.1`. **`ASSETS.md`**: libcompass 행(md5 `66ce0d05e80ced75c1949948cc8ad598`)·출처. **`config.yaml`**: `compass:` 섹션 추가, **기본 `source`는 ipnc 유지**(보드 확인 전). **README**: Compass 절·빌드 안내.

## 검증

```
go build ./... && go vet ./... && go test -count=1 ./...            → 전부 ok (태그 없음, CGO 없이)
go test -race -count=1 ./platforms/ambarella/compass/ ./internal/platform/ ./internal/audio/   → ok
GOOS=linux GOARCH=arm64 CGO_ENABLED=1 CC=<cv72 gcc> go vet -tags 'onnx live zmq compass' ./platforms/... ./source/... ./backend/...  → ok
TOOLCHAIN=…/cortex-a76-2025.02-gcc14.2-linux5.15 platforms/ambarella/build.sh
  → dist/bin/acused  ELF aarch64, 13.5MB
     NEEDED libcompass.so.1 · libresolv.so.2 · libm.so.6 · libc.so.6
     RPATH  $ORIGIN/lib:$ORIGIN/assets/lib:$ORIGIN/../lib
     요구 GLIBC ≤ 2.34, compass_audio_* 심볼 링크 확인
go run ./platforms/ambarella --config platforms/ambarella/config.yaml [--source compass] --print-config → compass 섹션 로드
```

- 보드 실행·실제 청크 수신은 **미검증**. ORT·모델 자산이 이 PC에 없어 `make_bundle.sh`는 돌리지 않았다(맥에 있음).

## 결정

- [GD-099](../decisions.md) — cgo 한 바이너리, `platforms/ambarella/compass/`, 16 kHz mono mix, 무음 채움·리셋·REFUSED 대체 규칙. GD-093(ipnc)은 보드 확인 뒤 Superseded 예정(지금은 기본값 그대로).

## 알려진 한계

- **보드 미검증**: 제품 보드 펌웨어가 Compass 1.3 audio 서비스를 갖췄는지 모른다. 없으면 첫 청크 없음 → `Err()` 재시도가 반복된다.
- 실행 파일이 `libcompass.so.1`을 **NEEDED**로 갖는다 → 묶음에 그 파일이 없으면 개발보드에서도 시작하지 않는다(`make_bundle.sh`가 확인). 개발보드(ipnc 없음)에서는 compass를 열지 않으므로 라이브러리만 로드된다(미검증).
- `ts_mono_ns`는 받아만 두고 쓰지 않는다(`stream_ts`는 샘플 카운트 기반 유지). 영상·이벤트 시각 정합이 필요해지면 그때.
- 맥 `ZIG=1` 빌드는 이번에 시험하지 않았다(glibc 대상만 2.34로 올림). 맥에서 빌드하려면 `assets/lib/libcompass.so(.1)`도 맥 쪽에 있어야 한다.

## 다음 할 일

1. **보드 확인(우선)**: SDK Audio Example 또는 이 바이너리 `--source compass`로 제품 보드에서 청크 수신 확인(카메라 캡처 속도·입력·GAP). 되면 `config.yaml` 기본값을 compass로, GD-093 Superseded.
2. **결과 출력(040 후보)**: `compass_event` 싱크 — user event 단위 결정 필요(제안: 위험 종류별 5~6개 + "all"; 번호 16개를 모든 플러그인이 공유). 상태 JSON(웹 탭용).
3. **플러그인 패키징(041 후보)**: `platforms/ambarella/plugin/`(plugin.conf·info.dat·startapp.sh·웹 탭 CGI) + `.enc` 스크립트(SDK `enc2_sign.sh`, `ENC2_KEY_DIR=cpro/plugin/vendor_kit/enc2_keys`). 레이아웃 bin/·lib/(rpath `$ORIGIN/../lib` 이미 포함).
4. 16k PCM 기준선 재측정·8k G.711과 비교(보드).
