아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: P2+P3 — Speech/ASR 설정 YAML 외부화 + 임계값 단일 소스화 (선행: 발화 클립 기준선)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고, SSoT는 리포 안의 문서·코드다.
이 작업은 [docs/Review_Improve.md](docs/Review_Improve.md) **P2+P3**(로드맵 015)이다: 재빌드 없이 speech·asr를
튜닝할 수 있게 YAML로 빼고, detect↔speech 임계값 이원화(P2: detect human_speech 0.60/0.75 vs speech FSM 코드 0.35/0.20)를
한 파일에서 의도적으로 관리한다. 로드맵 노트대로 **현 시드 클립엔 발화 클립이 0개**라, 기준선 확충을 선행 단계로 포함한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md, CLAUDE.md ← 현재 상태·절대 규칙·게이트·"작업 기록·커밋·프롬프트 규칙"
- docs/Review_Improve.md §P2+P3 ← 이 작업의 정본(설계 방향·YAML 스키마 예시 포함)
- docs/history/013_eval_harness.md, 014_aggregate_groups.md ← 하네스 사용법·기준선 재생성 규율(`--write-baseline` 후 diff 리뷰, GD-069)
- docs/decisions.md ← 최신 GD 확인(현재 GD-070까지 → 다음은 GD-071부터). GD-067(Go config 분리·human_speech 상향), GD-069(기준선=실측 고정), GD-031(Speech FSM 계약), GD-048~052(ASR 계약)
- 대상/참조 코드:
  - go_port/internal/speech/config.go ← `Config`+`DefaultConfig`(Enter 0.35/Exit 0.20 등) — YAML로 뺄 대상
  - go_port/internal/asr/config.go ← `Config`+`PreprocessConfig`+Default — YAML로 뺄 대상
  - go_port/internal/detect/yaml.go ← detect 로더. **건드리지 않는다**(parity 경로)
  - go_port/configs/event_detection.yaml ← Go 정본(GD-067). 여기에 확장 섹션 추가
  - go_port/internal/app/pipeline.go ← 주입 지점 이미 존재: `Options.SpeechCfg / AsrConfig / AsrPreprocessConfig`
  - go_port/cmd/acu-sed/main.go, cmd/acu-sed-smoke/main.go, cmd/acu-sed-eval/ ← `--config` 배선 지점
  - go_port/testdata/eval/seed_clips.yaml ← 매니페스트 형식·기준선 규율(파일 상단 주석 정독)
  - 발화 소재: `Python/src/temp_record/NNNN_processed.wav`(실측 녹음, 334개, gitignore 자산)

## 1) 이 작업의 성격
- **설정·기준선만** — 파이프라인 로직/parity/기본 동작 불변. 확장 섹션이 없으면 오늘의 `DefaultConfig()`와 **정확히 동일**해야 한다(동등성 테스트로 증명).
- detect 로더·골든·기존 eval 기준선(비발화 클립)은 값이 안 바뀌므로 그대로 green이어야 한다.

## 2) ★착수 전 확정할 계약 (설계표로 제시·승인 후 진행)★

(A) 발화 클립 기준선(선행 단계).
  - `Python/src/temp_record/*_processed.wav`에서 **발화 클립 4~8개**를 골라(짧은 발화/긴 발화/속삭임 등 다양하게, 파일명 고정) 시드 매니페스트에 추가하거나 별도 `speech_clips.yaml`로 둘지 결정.
  - 하네스 expect에 **`min_segment_cmds` / `min_asr_results`**(Result에 이미 있는 카운트) 필드 확장이 필요한지 확인 — 필요하면 `internal/eval`에 최소로 추가(과설계 금지). 발화 클립은 `--enable-speech-fsm`/`--enable-asr`(dummy ASR로 충분: 라벨 정확성은 008 골든 소관, 여기선 **트리거/세그먼트 발생 여부**가 관심) 상태로 평가.
  - GD-069 규율대로: 기대치는 **실측 후 고정**(도메인 추측 금지), 어긋나는 항목은 `TODO(tuning):` note.
  - 이 기준선이 (C)의 "외부화 전후 동작 불변" 증명 수단이 된다.

(B) YAML 스키마·로더.
  - `go_port/configs/event_detection.yaml`에 Go 확장 섹션(Review_Improve §P2+P3의 예시 스키마 기준):
    `speech_fsm:`(evidence_labels/ema_alpha/enter·exit_threshold/candidate_hold_steps/silence_hangover_steps/lookback·lookahead_seconds),
    `asr:`(trigger_category/lookback/tail_margin/max_audio/min_segment/collect_timeout/cooldown/poll_timeout + `preprocess:` 서브섹션).
  - 로더 배치: `internal/detect/yaml.go` 불변. 별도 로더(제안: `internal/speech.LoadFromYAML(path)`·`internal/asr.LoadFromYAML(path)` 또는 공용 `internal/config/runtime_yaml.go` — 순환 import 없는 쪽 택1, 근거 명시).
  - **부분 지정 허용**: 섹션 없음 → Default 전체. 섹션 있고 일부 필드만 → 지정 필드만 override(zero-value 함정 주의: 포인터/`*float64` 또는 명시 필드 존재 검사로 "0을 지정한 것"과 "미지정"을 구분할지 결정).
  - 초기값: 확장 섹션에 **현 Default와 동일한 값**을 명시로 채워 넣는다(동작 불변 + 이제부터 YAML이 단일 소스). detect human_speech(0.60/0.75)와 speech_fsm enter/exit(0.35/0.20)의 의도적 관계(컷팅은 관대, 이벤트/ASR 트리거는 엄격)를 **YAML 주석으로 문서화**.

(C) cmd 배선·동작 불변 증명.
  - `--config` 하나로 detect+speech+asr 로드(acu-sed / acu-sed-smoke / acu-sed-eval 모두). `--config` 없으면 기존 Default(오늘과 동일).
  - 증명 2종: ①동등성 단위 테스트(섹션 없는 YAML 로드 == DefaultConfig, DeepEqual) ②(A) 발화 기준선 + 기존 시드 기준선이 외부화 전후 동일 PASS.

승인받은 (A)~(C)를 decisions.md에 GD-071부터 추가(요약표 행 + 상세 **둘 다**).

## 3) 구현 (승인 후)
1. (A) 발화 클립 선정 → 하네스 실측 → 기준선 고정(expect 확장 필요 시 `internal/eval` 최소 수정+단위 테스트).
2. (B) 로더 + configs/event_detection.yaml 확장 섹션(Default 동일값 + 주석 문서화).
3. (C) cmd 3종 배선(app.Options 주입은 기존 지점 재사용). 
4. 전후 기준선 재실행으로 동작 불변 확인(diff 없어야 함 — 있으면 버그).

## 4) 테스트 (tag-free, -race)
- 로더: 섹션 없음=Default 동등 / 전체 지정 / 부분 지정(override만 적용) / 잘못된 값(음수 등) 에러 또는 명시 정책.
- eval expect 확장했다면 그 판정 단위 테스트.
- 기존 전체 게이트 + detect 골든 + resample 골든 green. 기존 -tags onnx/live/zmq 빌드 불변.

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# (자산 있으면) 발화+시드 기준선: ORT_DYLIB_PATH=<lib> CGO_ENABLED=1 go run -tags onnx ./cmd/acu-sed-eval evaluate \
#   --manifest testdata/eval/seed_clips.yaml --model ../Python/src/models/model_fixed_b1_15360.onnx \
#   --class-map ../Python/src/models/yamnet_class_map.csv   → 외부화 전후 동일 PASS
```

## 6) 기록 (완료 시) — CLAUDE.md 규칙
- decisions.md GD-071~ (요약표+상세). 
- **docs/history/015_runtime_yaml.md** 신규(자기완결형: 한 일/변경 파일/검증(전후 기준선 동일 증명)/GD/한계/다음).
- impl_history 인덱스 + **handoff "현재 상태" 갱신** + **Review_Improve.md §3 로드맵 갱신**(P2+P3 완료 표시, 다음=P4 조건부/미배정 후보).
- Python/src/ 불변(발화 클립은 읽기만).

## 7) 커밋 (슬라이스)
- 논리 슬라이스(①발화 기준선(+eval 확장), ②로더+YAML 섹션, ③cmd 배선+동등성 증명, ④문서). 각각 게이트 green 자족.
- history 015 + 인덱스 + handoff + Review_Improve 갱신 포함. 무관 파일 미스테이징. 커밋 후 해시 보고.

## 절대 규칙 재확인
- 파이프라인 로직·parity·기본 동작 불변(확장 섹션 부재 시 오늘과 완전 동일). detect/yaml.go 불변.
- 기준선 규율(GD-069): 실측 후 고정, `--write-baseline` 재생성 시 diff 리뷰, 조용히 덮어쓰기 금지.
- 기본 빌드 CGO-free. 과설계 금지(부분 지정 처리·expect 확장은 최소로). 불확실하면 진행 전 확인(특히 (B) 부분 지정 zero-value 정책).
````
