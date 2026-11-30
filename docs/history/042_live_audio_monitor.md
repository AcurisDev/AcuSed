# 042 — 원음 듣기: SDK가 준 오디오를 8090 모니터에서 Play/Stop

> 실행: 2026-11-30. 프롬프트 파일 없이 대화에서 진행. [GD-101](../decisions.md). 보드 미사용(패키지는 사용자 서명·설치 대기).
> 앞 작업: [history/041](041_plugin_packaging.md)(acuris_sed 0.1.0 설치·동작).

## 배경

- 플러그인 시험 중 사용자: "게인이 부족하다". SDK로 게인을 바꿀 수 있는지 확인 → **불가**(`compass_audio.h`: gain은 카메라 설정, 플러그인은 못 바꿈 · `compass_config`는 읽기 전용이고 오디오 항목 없음). 조정 수단은 카메라 웹 오디오 입력 볼륨과 AcuSed `audio.gain`(소프트웨어, `detect.yaml` level_gate가 원음 RMS -35 dBFS 아래 점수를 깎으므로 효과 있음)뿐이라고 답함.
- 이어서 요청: "SDK에서 받는 오디오를 8090으로 스트리밍, Play/Stop 버튼, 어느 정도 퀄리티와 크기로 들어오는지 알고 싶다, **들어오는 내용 그대로**".

## 한 일

1. **원음 tap** — `internal/audio/source.go`: `RawChunk`(PCM S16LE·Frames·Rate·Channels·Seq·Flags·Generation·TsMonoNs), `RawTapper` 인터페이스. 공개 API `acused.RawChunk`·`acused.RawTapper` 별칭(추가만 — SEIREN 영향 없음).
2. **compass** — `Source.SetRawTap`(atomic). 받기 루프에서 `stream.push` **전에** SDK 청크를 그대로 tap(게인·리샘플 전). 시험 `TestRawTapGetsChunkAsReceived`(tap은 1000 그대로, 엔진은 게인 ×4).
3. **웹** — `internal/web/live.go`: `EncodeLiveFrame`(헤더 32B "ACA1" + S16LE), `LiveAudio` 방송기(듣는 브라우저 0이면 무비용, 브라우저별 32청크 DROP_OLD), `/audio` 바이너리 WebSocket(설정 꺼지면 404). hello에 `live_audio`. `sink/web`: `Config.LiveAudio`, `Monitor.OnRawAudio`. 시험 `live_test.go` 4개(프레임 형식·복사, DROP_OLD, 꺼짐 404, 켜짐 hello+스트림+Stop 후 정리).
4. **화면** — `static/index.html`: "원음 듣기" 패널(hello `live_audio`일 때만). Play/Stop, 재생 볼륨(브라우저 전용 ×1~×16), 표시: 형식 · 샘플레이트/채널 · 청크(frames/B/ms) · 전송률(명목/실측 kbps) · 받은 청크/초 · 빠짐(seq/GAP/캡처 재시작) · 원음 RMS/피크 dBFS · 재생 버퍼/끊김. WebAudio로 받은 속도 그대로 `AudioBuffer`(브라우저가 재생 때만 변환), 지터 버퍼 300 ms.
5. **설정** — `output.web.live_audio`(기본 false). `internal/platform`이 웹을 켤 때 입력이 `RawTapper`면 `SetRawTap(mon.OnRawAudio)`(dump 감싸기 전 입력에), 아니면 "지원 안 함" 로그.
6. **패키지 0.1.1** — `config-plugin.yaml`에 `live_audio: true`(시험용, 제품 전 false), `info.dat` 버전 0.1.1·설명을 한 줄로(0.1.0에서 카메라 Information > Description이 비어 보였음).

## 검증

```
go build ./... && go vet ./... && go test -count=1 ./...                         → 전부 ok
go test -race -count=1 ./internal/web/ ./platforms/ambarella/compass/ ./internal/platform/  → ok
node --check (index.html 스크립트)                                               → 문법 OK
go run ./platforms/ambarella --config config-plugin.yaml --print-config          → live_audio: true
```

- 브라우저 실제 재생·보드 수신은 미검증(이 PC는 보드 네트워크와 다름 — 사용자가 0.1.1 설치 후 확인).

## 결정

- [GD-101](../decisions.md) — 원음 그대로·별도 `/audio`·기본 끔·DROP_OLD·compass만.

## 알려진 한계

- 원음 tap은 compass만(ipnc·ALSA 장치·파일은 아님).
- 인증 없음(LAN 전제) — 켜 두면 같은 네트워크 누구나 마이크를 들을 수 있다. 제품 배포 전 반드시 끈다.
- 16k mono 기준 256 kbps(+헤더 32B/100 ms). 여러 브라우저가 들으면 그만큼 늘어난다.

## 다음 할 일

1. 0.1.1 패키지 서명(사용자, passphrase) → 카메라에서 업데이트 설치 → 8090 Play로 원음 확인(샘플레이트·레벨·빠짐) → Description 표시 확인.
2. 게인: 원음 레벨(RMS·피크)을 보고 카메라 웹 입력 볼륨 또는 `audio.gain` 값 결정(목표: 시험 소리 -35 dBFS 이상, 바닥 잡음 -55 dBFS 아래).
