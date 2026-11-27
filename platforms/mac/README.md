# AcuSed — 맥(개발)

- 상태: active
- 갱신: 2026-11-27
- 범위: platforms/mac (GD-094)

개발용 플랫폼이다. 입력은 OS 오디오 장치(내장 마이크 · USB 오디오 · XMOS XVF3800 USB) 또는 WAV 파일.

## 준비

1. Go 1.25 이상, Xcode 명령줄 도구(CGO).
2. 자산을 `assets/`에 둔다 — 목록·출처·해시는 [ASSETS.md](ASSETS.md). git에는 없다.

## 빌드 · 실행

```bash
platforms/mac/build.sh                         # → platforms/mac/dist/acused
cd platforms/mac
dist/acused --config config.yaml               # 마이크 + 전체 기능 + 웹 모니터 http://<IP>:8080
dist/acused --config config.yaml --print-config   # 최종 적용 설정만 보기
```

설정은 전부 [config.yaml](config.yaml)에 있다(GD-097). 시험용 덮어쓰기:

| 플래그 | 뜻 |
|---|---|
| `--wav x.wav` | 입력을 WAV 파일로(파일 전체를 처리하려면 `--ring-buffer-seconds`를 파일 길이 이상으로) |
| `--web :8090` · `--name "이름"` | 웹 모니터 주소 · 머리글 이름 |
| `--jsonl out.jsonl` | 모든 메시지를 JSONL로 |
| `--dump in.wav` | 엔진이 실제로 받은 16k mono를 WAV로(진단) |
| `--log-verbose` | 프레임마다 상태까지 콘솔에 |
| `--timeout 60s` | 시간이 되면 끝낸다 |

XVF3800(USB)을 쓰려면 `audio.device.name`에 장치 이름 일부(예: `"XVF3800"`)를 넣는다. 채널은 장치에 맞춘다.

종료: Ctrl-C(graceful). 종료 코드 0 정상 · 1 엔진 치명 · 2 설정 오류.
