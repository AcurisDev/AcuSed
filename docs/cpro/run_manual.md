# acuris_sed 플러그인 패키지 만들기 · 설치 매뉴얼

- 상태: active
- 갱신: 2026-11-30 (0.1.1 기준)
- 범위: AcuSed를 CPRO CCTV 카메라(Ambarella CV72) 플러그인 `.enc`로 만들어 카메라에 설치하는 절차
- 배경·규칙 설명: [2026-11-27-cpro-ambarella-plugin-guide.md](2026-11-27-cpro-ambarella-plugin-guide.md) · 결정 GD-099~101

## 0. 한눈에 보기

```bash
cd /home/dev/project/cpro/AcuSed
# (버전 올리기: platforms/ambarella/plugin/web/info.dat 의 <version>)
TOOLCHAIN=/home/dev/project/cpro/toolchains/cortex-a76-2025.02-gcc14.2-linux5.15 \
  platforms/ambarella/make_plugin.sh          # 빌드 → 모으기 → tar → 서명(passphrase 입력) → 검증
# 결과: platforms/ambarella/dist/plugin/plugin-acuris_sed-V<버전>-<날짜>.enc
```

이 `.enc`를 맥으로 가져가 카메라 웹 **SYSTEM > PLUG-IN > Select file > Upload plug-in**으로 올린다.

## 1. 빌드 PC 준비 (한 번만)

빌드 PC는 WSL Ubuntu(`/home/dev/project/cpro`)다. 아래가 모두 있어야 한다.

| 항목 | 위치 | 확인 |
|---|---|---|
| Go 1.25 이상 | `/usr/local/bin/go` | `go version` |
| cv72 크로스 툴체인(gcc 14.2) | `/home/dev/project/cpro/toolchains/cortex-a76-2025.02-gcc14.2-linux5.15/` | `…/bin/aarch64-linux-gnu-gcc --version` |
| 플러그인 SDK v1.3.0 | `/home/dev/project/cpro/plugin/plugin-sdk-example_v1.3.0_20261117/plugin-sdk-example/` | `install/enc2_sign.sh`, `install/protect/` |
| 서명 키·인증서 | `/home/dev/project/cpro/plugin/vendor_kit/enc2_keys/vendor.key`, `vendor.crt` | 아래 1.2 |
| 자산(모델·라이브러리) | `/home/dev/project/cpro/AcuSed/platforms/ambarella/assets/` | 아래 1.1 |

### 1.1 자산 (git에 없음 — 맥에서 복사)

```
platforms/ambarella/assets/
├── models/model_fixed_b1_15360.onnx   15a75b28ae433ad920cbfec30b3f5d8e
├── models/yamnet_class_map.csv        3c6098fe90575edb5915864da2fbf1d9
├── models/scream_head_v1.onnx         01f5e4f32583f89354cf4c084a7c186b
├── models/iitp_model.onnx             a569a61fcc18547424bb84d8043263e8
├── models/iitp_model.labels.json      bcb05a3b5e380bf46f57eca54fa77fef
├── lib/libonnxruntime.so.1.25.1       97a06a56c4a8ade052e18f849ac9a84e
├── lib/libcompass.so.1                66ce0d05e80ced75c1949948cc8ad598   (SDK libs/bin/cv72/compass/)
└── lib/libcompass.so -> libcompass.so.1
```

확인: `cd platforms/ambarella/assets && md5sum models/* lib/*.so.*` 값이 위와 같아야 한다(목록 원본 `platforms/ambarella/ASSETS.md`).

### 1.2 서명 키

- `vendor.key`(비밀키, passphrase로 보호)와 `vendor.crt`(CPRO 발급, vendor ID 1001)가 `vendor_kit/enc2_keys/`에 함께 있어야 한다.
- **`enc2_keys/`는 절대 커밋하거나 남에게 보내지 않는다.** passphrase는 따로 보관한다. 잃으면 새 키를 만들고 CPRO에 인증서를 다시 받아야 한다(`vendor_kit/README.md` §4).
- 다른 곳에 두었으면 `ENC2_KEY_DIR=<폴더>`로 알려 준다.

## 2. 패키지 내용 바꾸기 (필요할 때)

| 바꿀 것 | 파일 |
|---|---|
| **버전** | `platforms/ambarella/plugin/web/info.dat` 의 `<version>` — 패키지 파일 이름도 이걸로 만든다. 업데이트할 때마다 올린다 |
| 엔진 설정(입력·게인·모델·웹·로그) | `platforms/ambarella/config-plugin.yaml` → 패키지의 `bin/config.yaml` |
| 판정 규칙 | `configs/engine/*.yaml` → `bin/rules/` |
| 플러그인 이름·실행 파일 | `platforms/ambarella/plugin/plugin.conf` (`PLUGIN_NAME=acuris_sed` — **바꾸면 다른 플러그인으로 설치된다**) |
| 시작 인자·웹 포트 방화벽 | `platforms/ambarella/plugin/script/startapp.sh` (`ARGS`, `WEB_PORT`) |
| 설명·메뉴 | `plugin/web/info.dat`, `plugin/web/pluginlang.json` |

`setup.sh`·`pre/post_startup.sh`·`script/uninstall.sh` 등은 SDK 원본 그대로 둔다(카메라 펌웨어가 부르는 약속).

**제품 배포 전 확인**: `config-plugin.yaml`의 `output.web.live_audio: false`(원음 듣기 끔), 필요하면 `output.web.addr: ""` + `startapp.sh`의 `WEB_PORT=`(8090 모니터 끔). 둘 다 인증이 없다.

코드나 설정을 바꿨으면 먼저 커밋한다 — 패키지의 `bin/BUILD_INFO`에 커밋 번호가 들어가고, 커밋 안 된 변경이 있으면 `-dirty`가 붙는다.

## 3. 만들기

### 3.1 한 번에 (권장)

VS Code 터미널에서 실행한다. **중간에 passphrase를 물으므로 사람이 직접 실행해야 한다.**

```bash
cd /home/dev/project/cpro/AcuSed
TOOLCHAIN=/home/dev/project/cpro/toolchains/cortex-a76-2025.02-gcc14.2-linux5.15 \
  platforms/ambarella/make_plugin.sh
```

진행 순서와 출력:

1. `plugin: acuris_sed  app: acused  version: 0.1.1  chipset: cv72` — 이름·버전 확인
2. 자산 확인(없으면 `자산 없음 — …`으로 멈춤)
3. `빌드: linux/arm64 tags 'onnx live zmq compass' …` — `platforms/ambarella/dist/bin/acused`(약 9 MB)
4. `✅ …plugin-acuris_sed-V0.1.1-<날짜>.bin (26M)` — 서명 전 tar.gz와 구성 목록
5. `ENC2: signing with …/enc2_keys` → **`Enter PEM pass phrase:`** — 키를 만들 때 정한 passphrase(입력이 화면에 안 보이는 게 정상)
6. `OK vendor 1001 (acuris)` · `manifest {"name":"acuris_sed","version":"0.1.1",…}` · `✅ …plugin-acuris_sed-V0.1.1-<날짜>.enc`

### 3.2 나눠서 (구성 먼저 확인)

```bash
# 1) 서명 없이 .bin까지 — 구성 확인용(passphrase 불필요)
NOSIGN=1 TOOLCHAIN=/home/dev/project/cpro/toolchains/cortex-a76-2025.02-gcc14.2-linux5.15 \
  platforms/ambarella/make_plugin.sh
ls -R platforms/ambarella/dist/plugin/_stage/acuris_sed     # 카메라 /mnt/plugin/acuris_sed/ 에 설치될 모습
cat platforms/ambarella/dist/plugin/_stage/acuris_sed/bin/BUILD_INFO

# 2) 서명 — 방금 빌드한 실행 파일을 그대로 쓴다(BIN=)
BIN=platforms/ambarella/dist/bin/acused platforms/ambarella/make_plugin.sh
```

### 3.3 결과물

| 파일 | 용도 |
|---|---|
| `platforms/ambarella/dist/plugin/plugin-acuris_sed-V<버전>-<날짜>.enc` | **카메라에 올리는 파일**(서명됨) |
| `…/plugin-acuris_sed-V<버전>-<날짜>.bin` | 서명 전 tar.gz — 올리지 않는다 |
| `…/_stage/acuris_sed/` | 패키지 내용(확인용) |

`dist/`는 git에 들어가지 않는다.

### 3.4 다시 검증하기 (선택)

```bash
P=/home/dev/project/cpro/plugin/plugin-sdk-example_v1.3.0_20261117/plugin-sdk-example/install/protect
$P/enc2_verify -r $P/root.crt platforms/ambarella/dist/plugin/plugin-acuris_sed-V0.1.1-20261130.enc
md5sum platforms/ambarella/dist/plugin/plugin-acuris_sed-V0.1.1-20261130.enc   # 맥으로 옮긴 뒤 비교용
```

## 4. 카메라에 설치

1. **맥으로 가져오기**: VS Code 탐색기에서 `AcuSed/platforms/ambarella/dist/plugin/`의 `.enc`를 오른쪽 클릭 → **Download…**. 맥에서 `md5 <파일>`로 3.4 값과 같은지 본다.
2. **올리기**: 카메라 웹(예: `http://192.168.100.187`) → **SYSTEM > PLUG-IN** → *Select file* → `.enc` 선택 → **Upload plug-in**.
3. **시작**: Plug-in list에서 `acuris_sed`를 고르고 **Start/stop**. Status가 `running`이면 된다. 한 번 running으로 두면 재부팅 때 자동으로 시작한다.
4. **확인**:
   - 모니터: `http://<카메라 IP>:8090` (시험 패키지에서만 켬). "원음 듣기" 패널의 Play로 SDK 원음을 들을 수 있다(`live_audio: true`일 때).
   - 로그(SSH): `tail -f /mnt/plugin/acuris_sed/logs/acused.log` — `compass: 오디오 받는 중 — PCM 16000 Hz 1ch …`가 보여야 한다. 카메라 웹 *Logs* 버튼으로 받을 수도 있다.

### 업데이트·제거

- **업데이트**: 새 버전 `.enc`를 그냥 올린다. 카메라가 `/mnt/plugin/acuris_sed/`를 지우고 새로 설치한다 — **보드에서 직접 고친 `bin/config.yaml`과 `logs/`는 사라진다.** 계속 쓸 값은 `config-plugin.yaml`에 넣고 다시 만든다.
- **제거**: PLUG-IN 화면 **Uninstall**.

## 5. 문제가 생기면

| 증상 | 원인·조치 |
|---|---|
| `자산 없음 — …/assets/…` | 1.1 자산을 복사한다 |
| `cv72 툴체인 없음` | `TOOLCHAIN=` 경로 확인 |
| `서명 키 없음 — …/vendor.key` | `enc2_keys/`에 key·crt를 두거나 `ENC2_KEY_DIR=` |
| `cannot read the private key … (wrong passphrase?)` | passphrase를 다시 입력(명령 재실행). 파일은 망가지지 않는다 |
| `vendor.crt is not the certificate of this key` | CPRO가 이 키로 발급한 `vendor.crt`인지 확인 |
| `name must be 1-63 of A-Z a-z 0-9 . _ -` | `plugin.conf` 이름이나 `info.dat` 버전에 다른 문자가 있다 |
| 카메라 업로드가 "decode"에서 실패 | 로그 메시지별 조치는 `cpro/plugin/vendor_kit/README.md` §5(인증서·서명·seal key·펌웨어 호환) |
| 설치됐는데 `running`이 안 됨 | 로그 `logs/acused.log` 확인. 예전 수동 설치본(`/mnt/plugin/acuris/acused`, `run.sh`)이 돌고 있으면 먼저 `./run.sh stop` — 실행 파일 이름·8090 포트가 겹친다 |
| 로그에 `첫 청크 없음` 반복 | 카메라 펌웨어가 Compass 1.3 audio를 지원하는지 확인 |
| 소리가 작다 | SDK로도 카메라 웹으로도 게인을 못 바꾼다. `config-plugin.yaml`의 `audio.gain`(배율, 기본 10)을 바꿔 다시 만든다 — 고역통과·리미터가 함께 걸려 잡음·찌그러짐이 덜 늘어난다(가이드 §5.5, GD-102). 빠른 시험은 보드의 `bin/config.yaml`을 고치고 Start/stop |

## 6. 패키지 기록

| 버전 | 날짜 | 내용 | `.enc` md5 |
|---|---|---|---|
| 0.1.0 | 2026-11-27 | 첫 패키지 — compass 16 kHz 입력, 8090 모니터 | `0653701aab7a7d74a1e3a7d95539f5e1` |
| 0.1.1 | 2026-11-30 | 원음 듣기(`live_audio: true`, 시험용), info.dat 설명 한 줄 | `520aeee118909f0372e8ebc1b7eaa82e` |
| 0.1.2 | 2026-11-30 | 게인 단계(GD-102): `gain: 10`, `highpass_hz: 80`, `limiter: true` | (서명 후 기록) |
