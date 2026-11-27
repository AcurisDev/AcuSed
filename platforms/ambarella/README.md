# AcuSed — Ambarella CV72 (CCTV SED 플러그인)

- 상태: active
- 갱신: 2026-11-27
- 범위: platforms/ambarella (GD-093, GD-094)

CPRO CCTV 제품 보드에 플러그인으로 올리는 플랫폼이다. 개발보드(ipnc 없음)도 같은 묶음으로 돈다.

| 보드 | 입력 | 설정 파일 |
|---|---|---|
| CCTV 제품 보드(카메라 앱 ipnc가 돈다) | 플러그인 오디오 포트 `127.0.0.1:60001`(G.711 µ-law 8 kHz) — 마이크는 ipnc가 독점 | `config.yaml` |
| 개발보드 | ALSA `dmic_gain` 48 kHz 2ch + DMIC Gain 210 고정 | `config-devboard.yaml` |

`run.sh`가 ipnc 실행 여부로 설정 파일을 고른다. 향후 CPRO 플러그인 SDK(C 인터페이스)가 오면 `main.go`의 입력에 붙인다.

## 빌드 (Ubuntu, Ambarella SDK — GD-096)

```bash
git clone git@github.com:AcurisDev/AcuSed.git && cd AcuSed
# 자산을 platforms/ambarella/assets/에 둔다 — ASSETS.md(git에 없음)
export CC=<Ambarella SDK>/.../aarch64-linux-gnu-gcc   # SDK가 주는 C 컴파일러
platforms/ambarella/build.sh                          # → dist/bin/acused
platforms/ambarella/make_bundle.sh                    # → dist/acused/ + dist/acused-<커밋>.tar.gz
```

맥에서는 `ZIG=1 platforms/ambarella/build.sh`(zig 크로스 컴파일, 개발 편의).

## 설치 · 실행 (보드)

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
- CCTV 보드: 웹 8080은 VCA 플러그인이 쓴다 → 8090. `run.sh`가 시작할 때마다 방화벽 ACCEPT를 넣는다(재부팅하면 사라짐). 입력 크기는 카메라 웹 설정 Audio Volume, Codec은 G.711 ulaw · 8,000Hz여야 한다(바꾸면 재부팅 전까지 플러그인 오디오가 끊긴다).
- 엔진 설정은 묶음의 `config.yaml`을 고친다. 환경변수는 `PORT`·`NAME`·`CONFIG`뿐.

보드 사실·실험 기록: `docs/history/033`(묶음), `034`(CCTV 보드·ipnc 입력), `035`(메모리), 보드 조사 `docs/cpro/`.
