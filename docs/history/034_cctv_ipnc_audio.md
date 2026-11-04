# 034 — CCTV 제품 보드 설치 + 카메라 앱(ipnc) 오디오 입력

> 실행: 2026-11-04(033 후속). 프롬프트 파일 없이 대화에서 진행. [GD-093](../decisions.md).
> 배경: 033 묶음을 **실제 CCTV 제품 보드**(CV72, CPRO 펌웨어, `root@192.168.100.187`)에 설치하려 했다.
> 이 보드에서는 카메라 메인 프로그램 `ipnc`가 마이크를 독점하고 있어서, 개발보드처럼 엔진이 ALSA로 마이크를 열 수 없었다.
> 결론: ipnc가 플러그인에 나눠 주는 오디오 포트(127.0.0.1:60001, G.711 µ-law 8kHz)를 읽는 입력(`--source ipnc`)을 만들어 엔진을 띄웠다.

## 한 일

1. **CCTV 보드 조사**(읽기 위주): 접속 방식, 저장 공간, 방화벽, 오디오 구성, ipnc 동작.
2. **설치**: 묶음을 `/mnt/plugin/acuris/siren/`에 풀었다(`/mnt/data` 없음).
3. **`run.sh` 수정**:
   - 웹 포트 8090으로 변경, 시작할 때마다 방화벽 ACCEPT 규칙 추가, 포트 사용 중이면 시작 거부, `open-port` 하위 명령.
   - PATH에 `/sbin`·`/usr/sbin`을 더한다.
   - ipnc가 돌면 `--source ipnc`를 쓰고 믹서는 건드리지 않는다.
4. **ALSA 공유 실험(dsnoop) — 실패, 원래대로 되돌림.**
5. **웹 설정 AAC 16kHz 시험** — 진짜 16k가 아님을 확인, 원래대로 되돌림(사용자).
6. **엔진 `--source ipnc`**(`internal/audio/ipnc.go`): 보드에서 기동 확인.

## CCTV 보드 사실 (2026-11-04 확인)

| 항목 | 값 |
|---|---|
| 접속 | SSH는 **비밀번호 로그인만**. `/`가 읽기 전용이라 키를 등록할 수 없다. 사용자가 ControlMaster 연결을 열고(`-o ControlPath=~/.ssh/cm-cctv`) 그 연결로 작업. **재부팅하면 SSH가 꺼진다** → 사용자가 다시 켜야 함 |
| fail2ban | `/root/f2b` — 비밀번호를 여러 번 틀리면 `iptables -I INPUT -s <IP> -j DROP`(시간이 지나면 해제). 포트를 마구 찔러도 잠길 수 있으니 한 번만 시도 |
| PATH | ssh 셸은 `/usr/local/bin:/usr/bin`뿐 — `ip`·`iptables`·`reboot`는 `/sbin`·`/usr/sbin` |
| 공간 | 루트 `/` 읽기 전용(527MB 여유). 쓰기 가능: `/mnt/plugin`(661MB, 플러그인 파티션), `/mnt/nand`(104MB), `/log`. **`/mnt/data` 없음** |
| glibc | 2.42 (묶음 바이너리·ORT 동작) |
| 방화벽 | iptables 1.8.10 legacy. 기본 정책 ACCEPT·규칙 없음(`CPRO_POLICY` 체인은 비어 있고 연결 안 됨). nat 테이블 없음. 규칙은 재부팅하면 사라짐 |
| 사용 중 포트 | 22·80(lighttpd 웹 관리)·554(RTSP, ipnc)·**8080(vca_core_app)**·8082·10007·10009·15769·62000, 루프백 60001~60005·61002~61005 |
| 사운드 카드 | card 0 `AMBEVK` — device 0 nau8822 코덱, 1 dummy, **2 = DMIC**(개발보드 `asound.conf`의 device 0과 다름) |
| `/etc/asound.conf` | `dmic_raw`(hw:0,**2**) → `dmic_plug` → `dmic_gain`(softvol "DMIC Gain"). `default` 정의 없음. 개발보드 것과 달라서 **묶음의 `etc/asound.conf`를 설치하면 안 된다**(`setup-audio`는 루트가 읽기 전용이라 어차피 실패) |
| 믹서 | 컨트롤 다수(nau8822). `DMIC Gain`은 **카메라 웹 Audio Volume이 정한다**(처음 Volume 5 = 193, 사용자가 웹에서 올린 뒤 230). 엔진 쪽에서는 건드리지 않는다 |
| PulseAudio | `--system`으로 돌지만 마이크는 쓰지 않음 |

### ipnc(카메라 메인 프로그램 `/root/ipnc`)

- `/etc/init.d/S90ipnc`가 실행. 영상 인코딩·RTSP·오디오·플러그인 데이터 제공·하드웨어 watchdog(`/dev/watchdog`)을 맡는다. **ipnc가 죽으면 watchdog이 보드를 재부팅**한다.
- 오디오: 재생 `hw:0,0`, 캡처 `dmic_gain`, 둘 다 **8000Hz** 2ch S16, period 800·buffer 4000, MMAP.
  - **자동 리샘플을 끄고**(`snd_pcm_hw_params_set_rate_resample`) 연다.
  - 재생·캡처를 **`snd_pcm_link`로 묶는다.**
  - 실패하면 1초마다 다시 시도하고 `/log/syslog/syslog.log`에 남긴다.
- 웹 설정(Audio encode)이 Codec·Sample rate를 정한다.
  - **ALSA 캡처는 설정과 상관없이 8000Hz**(`startup: cdev:dmic_gain rate:8000Hz`). AAC 16k를 골라도 8k를 늘려 인코딩한다.
  - **웹에서 코덱을 바꾸면 플러그인 오디오 포트에 재부팅 전까지 소리가 나오지 않는다**(두 번 재현).
- 플러그인: `/mnt/plugin/<이름>/pre_startup.sh`가 부팅 때 ipnc보다 먼저 실행된다(`/etc/init.d/preStartPlugin.sh` → `default_pre_startup.sh`). 포트 목록은 `/tmp/plugin/port.conf`(AUDIO=60001, META=60002, PTZ=60003, STREAM=60004, VIDEO=60005, USEREVENT_PROXY=60006, EVENT=61001).

### 플러그인 오디오 포트 60001 형식 (실측, 문서 없음)

접속만 하면 흐른다(요청 메시지 불필요). 64바이트 헤더(리틀엔디언 u32 16개).

| 필드 | G.711 ulaw 8k | AAC 16k |
|---|---|---|
| w0 패킷 길이 | 3664 | 3664 |
| w7 소리 바이트 | 800 | 516 |
| w8 샘플 수 | 800 | 1024 |
| w9 샘플레이트 | 8000 | 16000 |
| w11 비트 | 8 | 32 |
| w12·w14 | 초(가동 시간)·나노초 | 같음 |
| 소리 | µ-law 모노 800바이트(100ms), 나머지 0 채움 | 4바이트 AU 헤더 + ADTS AAC-LC 16k 2ch, 64ms |

- 접속 직후 64바이트 안내 패킷 1개(w5=2, w6=1, w8=10, 소리 없음).
- µ-law/A-law는 헤더로 구별되지 않는다. µ-law로 풀면 매끈하고 A-law로 풀면 들쭉날쭉해서 µ-law로 판정(웹 설정도 G.711 ulaw).

## dsnoop 실험 (실패 → 원복)

**방법**: `/mnt/plugin/acuris/pre_startup.sh`(부팅 훅)가 `ENABLE_DSNOOP` 파일이 있을 때만 `asound.dsnoop.conf`를 `/etc/asound.conf` 위에 bind mount한다(루트 파일시스템은 건드리지 않음). 그다음 재부팅.

| 시도 | 결과 |
|---|---|
| `dmic_raw` = dsnoop(hw:0,2, 16k, period 320) | ipnc 오디오 실패(period가 160/1600으로 강제됨 — ipnc는 `_near`라 원인 아님) |
| period 1600·buffer 8000 @16k (ipnc 쪽 정확히 800/4000) | ipnc 로그 `Rate doesn't match (requested 8000Hz, get 0Hz)` — ipnc가 자동 리샘플을 꺼서 plug가 16k→8k를 못 함. `arecord --disable-resample`로 재현 |
| 명시적 `type rate` 플러그인(16k→8k) 추가 | 파라미터 통과(`Set params success!`) → **`Streams link error: Function not implemented`** — dsnoop은 `snd_pcm_link` 미지원 |

- **결론**: ipnc를 고치지 않고는 ALSA로 마이크를 공유할 수 없다. 원복 완료(`ENABLE_DSNOOP` 삭제, bind 해제, 재부팅 후 ipnc 정상). 훅·설정 파일은 `/mnt/plugin/acuris/`에 남김(플래그 없으면 무동작).
- 남은 ALSA 방법(미시도): `file` 플러그인 탭(ipnc 경로 안에 사본을 빼는 지점 — link가 hw까지 전달됨). 단, 탭이 막히면 ipnc 오디오도 막혀 위험하다.

## `--source ipnc` (엔진)

- `internal/audio/ipnc.go` `IpncSource`(Source + ErrSource, 순수 Go — 빌드 태그·CGO 없음):
  - TCP 접속 → 헤더를 읽어 안내 패킷은 건너뛰고, µ-law를 표로 풀어 PCM16으로 만든다.
  - `captureCore`(LiveSource와 같은 적응기·stream_ts, GD-026/028)로 8k → 16k mono.
  - `bits≠8`(AAC 등)이면 웹 설정을 안내하는 오류를 낸다.
  - 3초 동안 소리가 없거나 연결이 끊겨도 오류를 낸다. 이 오류들은 `Err()`로 전달되어 RunInput 재시도 경로를 탄다(재접속해도 stream_ts 이어짐).
- `cmd/acu-sed`: `--source ipnc`, `--ipnc-addr`(기본 `127.0.0.1:60001`). `--mic-gain` 적용.
- `run.sh`: `pidof ipnc`면 `SRC=ipnc`(포트는 `/tmp/plugin/port.conf` AUDIO), 믹서·`/etc/asound.conf` 확인을 건너뛴다. `SRC=alsa`로 강제할 수 있다. 개발보드는 그대로.

## 검증

```
go_port: gofmt 깨끗 · go build/vet ./... · go test ./... green
         ipnc 테스트 6개 -race green(µ-law 표 기준값·대칭 / 1kHz 사인 8k→16k 진폭·주파수·샘플 수·ts 단조 /
         AAC 거부 / 멈춤·끊김 감지 / 접속 실패 / 재접속 후 ts 이어짐)
CCTV 보드(88d7fa4 묶음, /mnt/plugin/acuris/siren):
  - ./run.sh → "입력 ipnc 127.0.0.1:60001" · 방화벽 8090 열기 · 모니터 주소 http://192.168.100.187:8090/
  - 맥 → 보드 8090 HTTP 200 · 로그 error/panic/fatal 0 · 이벤트 실시간 출력
  - ipnc 마이크 RUNNING 유지(카메라 오디오 영향 없음) · CPU 약 21%(대부분 ipnc) · 메모리 여유 1.3GB
  - 사용자 확인: "8090으로 모니터링 잘됨"
  - status: ORT = 묶음 lib/, --source ipnc
```

## 실사용 결과와 방향 결정 (2026-11-04 후반)

**실측(사용자, CCTV 보드 실시간)**: 개발보드(48kHz 캡처 → 16kHz) 대비 **인식률이 크게 떨어진다. 특히 파열음**(총성·충격음 같은 순간음). 클래스별 수치는 재지 않았다.

**원인 분석**(1번만 확실하고, 2·3번은 추정이며 측정하지 않았다):
1. **8kHz 캡처 = 4kHz 위가 없다.** 파열음의 급격한 시작은 넓은 대역 에너지인데 상당 부분이 4kHz 위에 있다 → 시작이 뭉툭해지고 저음 덩어리만 남는다. YAMNet도 16k로 학습해 전화 음질 입력은 처음 보는 소리에 가깝다.
2. **순간음 검출기(`--gun-impulse`, GD-088)가 고역 비율에 기댄다.** 기준값은 16k 입력(8kHz까지)에서 잡았다 → 8k 입력에서는 고역 비율이 0 근처라 반응이 약할 것.
3. **레벨·클리핑**: 사용자가 웹 Volume을 올린 상태(DMIC 230)에서는 큰 파열음이 잘렸을 수 있다. µ-law는 큰 소리일수록 단계가 거칠다.

**검토한 선택지**:

| 방법 | 판단 |
|---|---|
| ALSA `file` 탭(ipnc 경로 안에서 16k 사본) | 품질은 가장 좋지만 드라이버·믹싱 경로를 바꾸는 일이라 시스템 변경이 크다 — **하지 않음** |
| 8k에 맞춰 조정(순간음 기준 재조정·헤드 재학습) | 4kHz 위 정보가 없어 한계가 분명하다. 보류 |
| **CPRO에 플러그인 오디오 스트림 품질 상향 요청** | **채택** |

**결정(사용자)**: CCTV 회사 입장에서 우리 엔진은 **플러그인**이다. 그들이 만들어 둔 구조(port.conf 포트, `pre_startup.sh` 훅, 플러그인 파티션)도 플러그인이 포트로 데이터를 받게 되어 있다. 그래서 오디오 드라이버와 믹싱을 공유하지 않고, **메인 프로세스(ipnc)에 오디오 스트림 품질을 높여 달라고 요청한 뒤 지금처럼 60001을 받는다.**

**CPRO 요청 항목(초안 — 아직 보내지 않음)**:
1. 캡처 속도를 16kHz 이상으로(48kHz면 가장 좋음 — 엔진이 128탭 필터로 16k로 내린다). 근거: hw:0,2는 16k·48k로 열린다(`arecord` 확인). ipnc는 설정과 상관없이 8k로 캡처하고, AAC 16k도 8k를 늘린 것이다.
2. 플러그인 오디오(60001)는 **압축 없는 PCM16**. 영상 스트림 인코딩(웹 설정 G.711 8k 등)과 분리해서, 캡처한 원음을 그대로 준다.
3. 헤더는 지금 구조를 유지하고 채널 수·코덱 구분 값만 명시(지금은 µ-law와 A-law를 헤더로 구별할 수 없다).
4. 버그: 웹에서 코덱을 바꾸면 재부팅 전까지 플러그인 오디오가 끊긴다(2회 재현).
5. 플러그인 스트림이 웹 Volume(DMIC Gain)의 영향을 받는지 확인. 가능하면 고정 게인이나 문서로 정한 값.
6. 8k 인코딩용으로 속도를 내릴 때 앨리어싱 방지 필터를 쓰는지 확인(카메라 오디오 품질).

**엔진 준비 상태**: `--source ipnc`는 헤더의 샘플레이트(w9)를 읽어 16k로 맞춘다 → **샘플레이트가 바뀌는 것만으로는 수정이 필요 없다.** PCM16(`bits=16`)이 오면 그 처리만 추가하면 된다. 헤더 형식이 확정되면 붙인다(형식이 정해지기 전에 추측해서 만들지 않는다).

## 커밋

`4a7418f`(run.sh 포트 8090·방화벽) · `d504097`(ipnc 소스) · `10340ee`(run.sh 입력 자동 선택) · `88d7fa4`(run.sh PATH) · 이 문서 커밋.

## 알려진 한계

- **8kHz(4kHz 대역)**: 유리 깨짐·사이렌 고음·총성의 날카로운 부분이 없다. **실사용에서 인식률이 개발보드보다 크게 떨어짐**(특히 파열음, 위 절). 클래스별 수치는 미측정. 첫 기동 직후 기침·`loud_unknown`·차량으로 EMERGENCY까지 올라간 기록이 있다 — 실제 소리였는지 확인하지 않았다.
- 웹에서 코덱을 바꾸면 재부팅 전까지 60001에 소리가 없다. 엔진은 3초 뒤 오류 → 재시도 5회 후 AUDIO_FATAL로 끝난다.
- 엔진은 부팅 때 자동 시작하지 않는다. 플러그인 `pre_startup.sh`는 ipnc보다 먼저 돌아서 그 자리에서 엔진을 띄울 수는 없다. 띄우려면 기다렸다가 실행하는 방식이 필요하고, 사용자 결정이 필요하다.
- 입력 크기는 웹 Audio Volume이 정한다. 사용자가 올린 뒤(DMIC 230) 레벨이 너무 커서 웹에서 다시 조정 중 — 적정 Volume 값은 미정.
- 진짜 16k 이상은 ipnc 쪽 변경이 필요하다 → CPRO 요청 방향으로 결정(위 절). 회신 전까지는 8k µ-law로 동작한다.

## 다음 할 일

- **CPRO 요청**(위 6항목) — 요청서 작성·전달은 사용자. 회신으로 헤더 형식이 정해지면 `IpncSource`에 PCM16(`bits=16`) 처리 추가.
- (선택) 8k µ-law 입력 성능 측정(맥, 평가 클립 → 8k µ-law → 엔진, 클래스별 비교) — 요청 근거이자 개선 후 비교 기준선. 보드 `--capture-dump`로 클리핑 확인.
- 웹 Audio Volume 적정값 정하기(사용자 조정 중).
- CCTV 보드 장시간 실행·감지 품질 확인.
- 부팅 자동 시작 여부(사용자 결정).
