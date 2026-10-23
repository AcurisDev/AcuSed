# 028 — Ambarella CV72 보드 기동 (설치·오디오 경로·게인·보드 검증·CPU 표시)

> 실행: 2026-10-21. [GD-086](../decisions.md)·[GD-087](../decisions.md). 프롬프트 파일 없이 대화에서 진행.
> **2026-10-23 변경**: SSH 이름 `cpro`, IP **192.168.100.188**(맥과 같은 대역). 아래 본문의 `ssh Ambarella`·192.168.0.100은 당시 값 — 명령에서는 `cpro`로 바꿔 쓴다.
> 목적: 타사 대표 대상 데모용 Ambarella CCTV 보드에 Go 엔진을 올려 마이크 → 웹 모니터까지 실동작. 리포의 기존 배포 타깃(GD-032)은 RockChip이었고 Ambarella 기록은 이 문서가 처음이다.

## 접속

- `ssh Ambarella` — `~/.ssh/config`에 이미 있음: **192.168.0.100, root, 키 인증 동작**(BatchMode 접속 OK). 맥(192.168.100.50)과 대역이 다르지만 라우팅됨(ping ~5ms).
- USB 시리얼 콘솔도 있음(보드에 115200bps agetty) — 네트워크 장애 시 비상용.

## 보드 사양 (실측)

| 항목 | 값 | 비고 |
|---|---|---|
| 칩/OS | **Ambarella CV72**, Cooper SDK 2.5.2, Linux 5.15.190 aarch64, systemd | |
| CPU | **2코어 Cortex-A76**(CPU part 0xd0b) | A53 예상보다 훨씬 빠름 |
| 메모리 | 1.27GB(여유 ~1.1GB) | |
| glibc | 2.40 | 바이너리 요구 2.17 ↑ OK |
| 저장 | `/` 457MB 중 **여유 22MB(95%)** · **`/mnt/data` eMMC(mmcblk0p8) 2.7GB, 여유 1.7GB** · `/tmp`는 tmpfs | **루트에 쓰지 말 것** |
| 오디오 | card0 `AMBEVK` DMIC `hw:0,0`, **2채널 고정**, 8–48kHz, S16/S24/S32. PulseAudio 상주 | |
| 기타 | 보드 시계 틀림(2025-04-15), **인터넷 안 됨**(외부 파일은 맥에서 받아 scp) | |

## 예전 Python 환경 (사용자 기억 재구성)

- 가상환경 `/mnt/data/venvs/acu_sed`(python3.12) — **onnxruntime 1.25.1**, `capi/libonnxruntime.so.1.25.1` 단독 라이브러리 포함.
- 코드는 **NFS**: `192.168.0.155:/home/dev/project/acu_sed` → `/mnt/nfs`(`/root/start_nfs.sh`, `/root/acu_sed → /mnt/nfs`). 지금은 마운트 안 됨. `/mnt/data` 자체는 NFS가 아니라 보드 eMMC.
- 실행 기록(`/root/.ash_history`): `python scripts/smoke_phase3_live_sed_onnx.py --audio-backend alsa-pcm --device dmic_gain --mic-gain 1.0|2.0`.
- 처음에 `find / -xdev`로 찾아 onnxruntime이 "없다"고 오판했다 — `-xdev`가 `/mnt/data` 파티션을 건너뛴 탓. **보드에서 찾을 땐 `/mnt/data`도 따로 볼 것.**

## 설치 (현재 상태)

```
/mnt/data/siren/            (약 36MB)
  acu-sed                   ← go_port/bin/acu-sed-linux-arm64-full
  run.sh                    ← tools/board/run_ambarella.sh
  models/  model_fixed_b1_15360.onnx · yamnet_class_map.csv · iitp_model.onnx · iitp_model.labels.json · scream_head_v1.onnx
  configs/ event_detection.yaml
```
- ORT: 새로 받지 않고 **venv의 1.25.1을 그대로** `ORT_DYLIB_PATH`로 쓴다. 엔진(onnxruntime_go v1.22.0)은 C API 22를 요청 → 1.25가 하위호환으로 제공(실동작 확인).
- 실행: `ssh Ambarella` → `cd /mnt/data/siren && ./run.sh` (Ctrl-C로 graceful) · `BG=1 ./run.sh`(백그라운드, 로그 `/tmp/siren.log`) · `NAME="CCTV-01 · 회의실" GAIN=1.5 DMIC=180 PORT=8080 ./run.sh`. 끄기 `pkill -INT acu-sed`.
- 모니터: 맥 브라우저 `http://192.168.0.100:8080`.
- **업데이트**(맥에서): `./acu-run.sh build-arm64` → `ssh Ambarella 'pkill -INT acu-sed'` → `scp go_port/bin/acu-sed-linux-arm64-full Ambarella:/mnt/data/siren/acu-sed` → `ssh Ambarella 'cd /mnt/data/siren && BG=1 ./run.sh'`. 설정·모델·스크립트도 같은 식으로 scp.

## 오디오 경로 — 문제와 조치

1. **입력이 −71dBFS로 너무 작았다.** `/etc/asound.conf`가 `dmic_hw → dmic_plug → dmic_gain`(softvol "DMIC Gain", −40~+40dB, 256단계)을 만들고 **ALSA 기본 캡처 = dmic_gain**인데, PulseAudio가 돌고 있어 miniaudio 자동 백엔드가 **Pulse를 골라 하드웨어를 직접 잡으며 softvol을 건너뛰었다.**
   → `--capture-backend alsa` 추가(GD-086). −71 → −36dBFS(Python `alsa-pcm/dmic_gain`과 같은 조건).
2. **`--device`가 장치 선택에 쓰이지 않던 결함**(오류 메시지에만 쓰였고 항상 기본 장치) → 이름 정확/부분 일치로 실제 선택, 못 찾으면 사용 가능 목록과 함께 실패.
3. **`--mic-gain`**(소프트웨어 배율, 클리핑) 추가 — Python `--mic-gain` 대응. 단, 클리핑은 그 앞 ALSA softvol에서 생기므로 레벨 조정은 DMIC Gain으로 한다.
4. **DMIC Gain 출고값 237(+33.5dB)은 과했다**: 조용한 방 RMS −36dBFS·말소리 피크 −4dBFS → 엔진 음량 기준(감지 하한 −55, 정적 −60, GD-080 침묵 오탐 차단)이 무력화되고 큰 소리는 클리핑. **189(+18.6dB)**로 낮춤: 조용한 방 RMS −51 / 피크 −40dBFS(맥과 같은 범위), YAMNet이 "백색잡음" 대신 "정적". `run.sh`가 시작 때마다 189로 맞춘다(`DMIC=` 로 변경).
5. 가까운 박수 시험(189): 최대 피크 **−0.6dBFS**(클리핑 직전), 보통 −6~−16. → **가까이서 데모하면 180(약 −3dB) 권장**, 2~3m 설치 높이면 189 유지 가능. 목표치: 큰 소리 피크 −10~−3dBFS(0 금지), 이어지는 위험 소리 RMS −35dB 이상(엔진 가중치 100% 구간).

## 검증

| 항목 | 결과 |
|---|---|
| 보드에서 Python 대조 골든 테스트(크로스 컴파일한 `go test -c`를 `/tmp`에서 실행 후 삭제) | **detect 37 · logmel 8 · audio 80 · asr 68 PASS, FAIL 0** (SKIP 3은 진단용 탐침 — 맥에서도 평소 SKIP) |
| 실시간(마이크 + 전 기능: YAMNet·비명 헤드·사이렌 패턴·복합 사건·Speech FSM·ASR·웹) | 정상 동작, 맥 브라우저에서 "실시간 연결" |
| CPU / 메모리 | **엔진 ~11%(코어 하나 기준, 2코어=최대 200%) · 보드 전체 5~6% · RSS 66~74MB** |
| 맥 비교 | 엔진 ~20%(10코어 맥, 48k→16k 리샘플 포함) · 94MB(최대치) |

## 모니터에 CPU·메모리 표시 (GD-087)

`web.RunStats`가 2초마다 `sys_stats`(엔진 CPU % — getrusage, 코어 하나 기준 / RSS — 리눅스 `/proc/self/statm` 현재값, 맥은 최대치 / 기기 전체 CPU — 리눅스 `/proc/stat`)를 보낸다. 머리글 "CPU 11% · 67MB" 칩, 마우스를 올리면 상세, 코어당 70% 넘으면 경고색.

## 변경 파일 / 커밋

| 커밋 | 내용 |
|---|---|
| `0793dab` | `audio.CaptureConfig.Backend/Gain`, `live.go` 백엔드 강제·장치 이름 선택, `--capture-backend`·`--mic-gain`, `tools/board/run_ambarella.sh`, 게인 테스트 |
| `4e14a72` | `web/stats*.go`(sys_stats), 허브 스냅샷, 모니터 CPU 칩 |
| `e4e8824` | `run.sh`가 DMIC Gain 189 설정 |

게이트: `go build/vet/gofmt/test -race ./...` green · 태그 빌드 · arm64 크로스 빌드.

## 알려진 한계 / 남은 것

- **부팅 시 자동 시작**(systemd 등록)은 보드 설정 변경이라 하지 않음 — 데모 전 사용자 결정.
- **장시간 안정성**(몇 시간 연속) 미확인.
- **보드 마이크로 감지 품질** 미확인(맥 1ch vs 보드 DMIC 2ch 다운믹스, 음색 차이). 이상하면 `--capture-dump`로 녹음해 맥 결과와 비교.
- 음량 기준(감지 하한 −55dB)은 보드 바닥 잡음(−51dB)보다 낮아 "완전 정적일 때 감지 차단"은 여전히 약함 — 현장에서 −48dB 정도로 보드별 조정 후보.
- 보드 시계가 틀림(화면 시각은 브라우저 기준이라 데모 영향 없음).
- NPU 가속: CV72는 CVflow(RKNN 아님). CPU로 충분해 **다음 문제**로 미룸(사용자 결정).
- `alsactl` 데몬이 믹서 값을 저장할 수 있어, DMIC Gain 189가 재부팅 후에도 남을 수 있다(출고값은 237).
