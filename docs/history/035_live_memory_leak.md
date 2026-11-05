# 035 — 무기한 실행 메모리 누수 수정 (이벤트 메시지 누적)

> 실행: 2026-11-05. 프롬프트 파일 없이 대화에서 진행. 결정 변경 없음(GD-093까지 그대로).
> 발견: CCTV 제품 보드(034)에서 엔진을 띄워 두었더니 웹 모니터의 메모리(RSS)가 처음 80MB 근처에서 100MB를 넘었다.
> 식사 후(몇 시간 뒤)에는 300MB 가까이 찼다. 보드 메모리는 약 1.8GB다. 메모리가 바닥나면 OOM killer가
> ipnc를 죽일 수 있고, 그러면 watchdog이 카메라를 재부팅한다 — 제품 보드에서는 심각한 문제다.

## 원인

큐가 아니라 **큐 뒤에서 결과 집계용으로 쌓는 목록**이었다. 큐(`rt.Queue`)는 원래 bounded이고 넘치면 버린다.

| 위치 | 쌓인 것 | 비중 |
|---|---|---|
| `internal/app/pipeline.go` `events` | 이벤트 소비자가 처리한 **모든 메시지** — `yamnet_scores`(판정 프레임마다)·`severity_status`(등급이 NORMAL이 아닐 때 프레임마다)·`class_event`·`severity_change`·`asr_result`. 끝날 때 `Result`의 **개수를 세는 데만** 썼다 | **주범** |
| `internal/rt/supervisor.go` `events` | 시스템 이벤트 전부(큐가 넘칠 때마다 나오는 `QUEUE_FULL` 포함) | 평소에는 적음 |
| `segment.CollectorNotifier.files` | 저장한 구간 알림. ZeroMQ를 안 쓰면 **라이브 실행의 기본 notifier** | 느림 |

- 이 집계는 파일을 한 번 돌리고 끝나는 실행(parity·smoke·평가 하네스)용으로 만든 것이다. 라이브 실행(`--timeout 0`, 무기한)도 같은 코드를 타면서 끝없이 쌓였다.
- 웹 모니터의 기록(`internal/web/hub.go`)은 처음부터 `appendCapped`로 개수를 제한해 두어서 문제가 없었다.

## 수정 (커밋 `76f8a59`)

- **pipeline**: 메시지를 보관하지 않는다. `eventTally`가 도착할 때 종류별 개수와 `FinalSeverity`만 갱신한다. `Result` 값은 이전과 같다.
- **Supervisor**: 이벤트 목록은 최근 `SupervisorEventsKept`(256)개만 남긴다(백킹 배열 재사용). `Counts`는 전체를 센다.
- **CollectorNotifier**: 목록은 최근 `CollectorKept`(1024)개만 남긴다. `Count()`는 전체 개수(`total`)를 센다.

## 검증

**회귀 테스트**(`internal/app/memory_test.go` `TestPipelineMemoryBoundedLongRun`):
- 끝없이 소리를 흘리는 소스(작은 링, 라이브와 같은 조건)와 상승·하강을 반복하는 stub 모델로 구동한다.
- SED 프레임 5000번째와 60000번째에서 GC 후 힙을 잰다.

| | 힙 증가(55k 프레임) | 프레임당 |
|---|---|---|
| 고치기 전 | 19.71MB | 376B |
| 고친 뒤 | 0.01MB | 0.1B |

- 기준: 1MB 미만. 약 0.6초에 끝난다(`-short`면 건너뜀).
- 처음에는 FileSource와 큰 링으로 짰는데 시간 초과가 났다. detect가 SED보다 느리면 `sed_score` 큐가 오래된 것을 버리므로(DROP_OLD, 설계) 처리 프레임 수가 `MaxWindows`에 못 미쳐 종료되지 않은 것이다 → 측정이 끝나면 hook에서 `cancel()`.
- 상한 테스트: `rt/supervisor_cap_test.go`, `segment/notifier_cap_test.go`.

**실제 모델 비교**(맥, 고치기 전/후 바이너리를 동시에):
- 입력: `sample_data` 전부를 이은 30분 음원. 설정은 보드와 같다(ASR·음성 FSM·사이렌·순간음·복합·정규화). 측정은 `GODEBUG=gctrace=1`.

| | 처리 중 live heap | 결과 |
|---|---|---|
| 고치기 전 | 223 → 231 → 239 → 248 → 257 → 265 → 271MB (30분 음원에 **+48MB**, 프레임당 약 13KB → **시간당 약 100MB**) | sed_score 3748 · class_event 1829 · severity_change 258 · severity_status 2619 · asr 4 · 최종 WARNING |
| 고친 뒤 | 222 → 221 → 230 → 222 → 221MB (평평) | **같음** |

- 절대값 200MB대는 시험 방식 때문이다(30분 음원 전체를 링·파일 소스에 올림 — 두 바이너리에 똑같이 들어감).
- ASR·음성 FSM·검출기·ONNX Runtime 쪽에서 추가로 늘어나는 것은 보이지 않았다.
- 실제 메시지는 stub보다 훨씬 크다(프레임당 약 13KB). 보드에서 본 "몇 시간에 80→300MB"와 같은 속도다.

**CCTV 보드**(`76f8a59` 묶음, `/mnt/plugin/acuris/siren`):
- 이전 엔진은 OOM 기록 없이 정상 종료 신호로 꺼져 있었다(사용자가 끔).
- 교체 후 시작 RSS 76MB(RssAnon 50MB + RssFile 26MB). 12분 뒤 웹 모니터 72MB — 사용자 확인: "메모리 사용량은 변화가 없어 보이네".
- 보드 안 기록기: `/tmp/siren_rss.log`(1분마다 VmRSS·RssAnon·RssFile, 엔진이 끝나면 멈춤, 재부팅하면 사라짐).

**게이트**: gofmt 깨끗 · `go build/vet ./...` · `go test ./...` green · `-race`(app·rt·segment) green.

## 알려진 한계

- 보드 장시간(수 시간 이상) 추이는 이 문서 작성 시점에 아직 짧다.
- 파일 입력도 무기한 모드(`--timeout 0`)면 음원이 끝나도 종료하지 않고 기다린다(기존 동작, 이번에 확인).
- `Result.SystemEvents`는 이제 최근 256개만 담는다. 개수는 Supervisor `Counts`에 있다(Result에는 노출하지 않음).

## 다음 할 일

- CCTV 보드에서 몇 시간 이상 RSS 평평한지 확인(`/tmp/siren_rss.log`).
- 기존: CPRO 플러그인 오디오 스트림 품질 요청(034), 부팅 자동 시작 여부(사용자 결정).
