# 033 — CCTV 보드용 설치 묶음 (ORT·오디오 설정 포함)

> 실행: 2026-11-04. 프롬프트 파일 없이 대화에서 진행. 결정 변경 없음(GD-092까지 그대로).
> 배경: 개발보드(Ambarella CV72, `ssh cpro`)에서 돌던 엔진을 **같은 보드를 쓰는 실제 CCTV 보드**에 설치하려 한다.
> 개발보드는 ONNX Runtime을 예전 Python 가상환경에서 빌려 썼고, 마이크 게인은 CPRO SW팀이 넣어 준 `/etc/asound.conf`에 의존했다 —
> 새 보드에는 둘 다 없을 수 있다.

## 한 일

1. **개발보드 보관**(`ambarella/`, 미추적): 동작 중인 설치본 `/mnt/data/siren` 전체, ORT 라이브러리, 사운드 설정 파일을 맥으로 복사(보드 md5와 일치 확인).
2. **`run.sh` 수정**(`tools/board/run_ambarella.sh`):
   - ORT 기본 경로 = 묶음의 `lib/libonnxruntime.so.1.25.1`(없으면 개발보드 venv 것 — 기존 설치 호환).
   - `/etc/asound.conf`에 `pcm.dmic_gain`이 없으면 시작하지 않고 `./run.sh setup-audio`를 안내(게인 없이 돌면 −71dB로 아주 작게 들어간다 — 028).
   - `setup-audio`: 묶음의 `etc/asound.conf`를 `/etc`에 설치(기존 파일은 `/etc/asound.conf.bak.<시각>`으로 백업, 같으면 그대로) → DMIC Gain 컨트롤 생성·210 → `alsactl store`(재부팅 후 복원).
   - `status`가 쓰는 ORT 경로 출력.
3. **`tools/board/asound.conf`**: 개발보드 `/etc/asound.conf` 사본(softvol `dmic_gain`, −40~+40dB, 256단계).
4. **`tools/board/make_ambarella_bundle.sh`**(맥): 크로스 빌드 + 저장소 모델·설정 + ORT → `ambarella/bundle/siren/` + `ambarella/siren-<커밋>[-dirty].tar.gz`. `BUILD_INFO`(커밋·빌드 시각·go/zig 버전)와 `MANIFEST.md5`(보드에서 `md5sum -c`) 포함. 032가 남긴 "보드 바이너리가 어느 커밋인지 모른다" 문제를 묶음 단위로 해결.

## 개발보드 확인 사실 (2026-11-04)

| 항목 | 값 |
|---|---|
| ORT | `/mnt/data/venvs/acu_sed/lib64/python3.12/site-packages/onnxruntime/capi/libonnxruntime.so.1.25.1`, 19.3MB, 단독 파일 |
| ORT 의존 | libc·libm·libdl·librt·libpthread·libstdc++·libgcc_s만. 요구 심볼 최대 GLIBC_2.27·GLIBCXX_3.4.21 (보드 glibc 2.40) |
| 같은 폴더 `libonnxruntime_providers_shared.so` | 추가 실행 장치용 — **묶음에 넣지 않고 CPU 실행 확인**(엔진 정상 기동) |
| 기존 설치 바이너리 | 맥 `go_port/bin/acu-sed-linux-arm64-full`(10-23 13:14 빌드)과 md5 동일 → 정규화 커밋 `8889112` 직전 작업 트리로 추정 |
| 모델 5개 | 저장소 원본(`Python/src/models`, `tl_model/deploy/models`)과 md5 전부 동일 |
| 설정 | `go_port/configs/event_detection.yaml`과 동일 |
| 공간 | 루트 여유 22.7MB, `/mnt/data` 여유 1.7GB. 묶음 압축 29MB, 풀면 약 55MB |
| 사운드 관련 파일 | `/etc/asound.conf`(CPRO 커스텀, 2026-05-14), `/var/lib/alsa/asound.state`(DMIC Gain 210 저장), `/etc/alsa/`, `/etc/pulse/`, `/etc/init.d/S80pulseaudio`(PulseAudio 상주 — 그래서 `--capture-backend alsa`) |

## 보관 폴더 (`PyToGo/ambarella/`, `.gitignore`)

```
ambarella/
  ort/                              ← 묶음이 가져가는 ORT(libonnxruntime.so.1.25.1 + providers_shared)
  board_snapshot_2026-11-04/        ← 개발보드 그대로
    siren/                          (보드 /mnt/data/siren + lib/ORT)
    board_files/etc/…, var/lib/alsa/asound.state
    board.md5
  bundle/siren/                     ← make_ambarella_bundle.sh 결과
  siren-457ff4c.tar.gz              ← 결과 압축
```

## CCTV 보드 설치 절차

```bash
# 맥(PyToGo 루트)
tools/board/make_ambarella_bundle.sh                 # → ambarella/siren-<커밋>.tar.gz
scp ambarella/siren-<커밋>.tar.gz <보드>:/mnt/data/
# 보드
cd /mnt/data && tar xzf siren-<커밋>.tar.gz && cd siren
md5sum -c MANIFEST.md5                               # 전송 확인
./run.sh setup-audio                                 # 새 보드에서 한 번(/etc/asound.conf 설치·게인 저장)
./run.sh                                             # 시작 → 주소 출력
```

- 같은 위치(`/mnt/data/siren`)에 덮어쓸 때는 먼저 `./run.sh stop`(실행 중인 바이너리는 덮어쓸 수 없다 — Text file busy).
- CCTV 보드에서 먼저 볼 것: `/mnt/data`처럼 쓰기 가능한 큰 파티션, glibc 2.27 이상, `/etc` 쓰기 가능 여부(읽기 전용이면 setup-audio가 실패를 알린다), PulseAudio 상주 여부, 마이크 카드 번호(run.sh는 `-c 0` 가정).

## 검증

- 커밋 `457ff4c`로 묶음 생성(`commit: 457ff4c`, dirty 아님). Go 코드 변경 없음.
- 개발보드 `/mnt/data/bundle_test`에 풀어 시험(기존 `/mnt/data/siren`은 건드리지 않음):
  - `md5sum -c MANIFEST.md5` 전부 OK
  - `setup-audio`: "이미 같은 내용" → DMIC 210 → `alsactl store` 성공
  - `./run.sh`: 기동·웹 응답, 맥에서 `http://192.168.100.188:8080` 200, 로그 error/panic 0
  - 엔진 프로세스 메모리 맵에서 `/mnt/data/bundle_test/siren/lib/libonnxruntime.so.1.25.1` 확인(venv 아님)
  - 시험 후 `./run.sh stop`, 시험 폴더·tar 삭제
- 시험하지 않은 것: `/etc/asound.conf`가 없는 보드에서의 setup-audio 설치 경로(개발보드엔 이미 같은 파일), CCTV 보드 자체.

## 알려진 한계

- ORT는 Python 휠에서 꺼낸 1.25.1이다. 공식 C 배포판이 아니어서 다른 버전으로 바꾸려면 다시 확인해야 한다.
- `run.sh`는 사운드 카드 0번을 가정한다(`amixer -c 0`). CCTV 보드의 카드 구성이 다르면 수정 필요.
- 개발보드의 기존 설치본(`/mnt/data/siren`)은 여전히 10-23 바이너리다(이번에 교체하지 않음).

## 다음 할 일

- CCTV 보드 접속 정보 받으면 위 "먼저 볼 것" 점검 → 묶음 설치.
- 부팅 자동 시작(systemd) 여부는 여전히 사용자 결정 대기.
