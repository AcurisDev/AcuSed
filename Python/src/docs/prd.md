# PRD: Real-time Audio SED + FSM 기반 Segment Pipeline

## 관련 문서

* 구현 계획: [docs/plan.md](plan.md)
* 결정 기록(정책/규약/스키마): [docs/decision.md](decision.md)

## 1. 목적 (Purpose)

본 프로젝트의 목적은 **실시간 오디오 입력 스트림**으로부터 음성을 안정적으로 수집하고, **YAMNet 기반 SED(Sound Event Detection)** 결과를 활용하여 다음을 동시에 달성하는 것이다.

* Speech 구간을 정확히 잘라내고 (FSM 기반)
* Speech가 아닌 **중요 음향 이벤트(비명, 유리 파손 등)** 를 탐지·해석하며
* 잘라낸 음성 세그먼트를 **후단 KWS(Keyword Spotting)** 시스템으로 전달할 수 있는
* **안정적이고 확장 가능한 오디오 파이프라인**을 구현한다.

본 PRD는 **KWS 자체 구현은 범위에서 제외**하며, KWS는 **독립 프로세스**로 동작한다고 가정한다.

---

## 2. 범위 (Scope)

### 포함

* 실시간 오디오 입력 처리
* Ring Buffer 기반 오디오 버퍼링
* YAMNet SED score 스트리밍
* FSM 기반 speech/silence 판단
* Speech segment 추출 및 파일 생성
* **Non-speech SED 기반 이벤트 분석 (비명, 유리 파손 등)**
* ZeroMQ를 통한 KWS 프로세스 알림
* 오디오 장치 오류 처리 및 재시도 로직

### 제외

* KWS 모델 구현 및 추론 로직
* KWS 결과 처리 (알림/서버 연동 등)
* UI / 시각화 (엔진 외부 구성)

---

## 3. 전체 아키텍처 개요

### 프로세스 구성

* **Main Audio Process**

  * 실시간 오디오 입력 및 SED/FSM/Event/Segment 처리

* **KWS Process (외부)**

  * 파일 기반 speech segment를 입력으로 받아 추론 수행

본 PRD는 **Main Audio Process**만을 정의한다.

---

## 4. Thread 구성 (Main Audio Process)

### Thread 목록

1. **Audio Input Thread**
2. **YAMNet SED Thread**
3. **Speech FSM Thread**
4. **Segment Extractor Thread (Speech)**
5. **Event Analyzer Thread (Non-speech SED)**
6. **Supervisor Thread (선택, 권장)**

각 Thread는 동일 프로세스 내에서 동작하며, 서로 직접 호출하지 않는다.

---

## 5. 데이터 전달 원칙

### 5.1 오디오 데이터

* **Ring Buffer**를 통해 공유
* Single Writer: Audio Input Thread
* Multi Reader:

  * YAMNet SED Thread
  * Segment Extractor Thread
* Queue 사용 금지 (대용량/고빈도 데이터)

### 5.2 제어 / 판단 데이터

* **thread-safe Queue** 기반
* Drop 허용 (실시간 보호 목적)

---

## 6. 컴포넌트별 상세 요구사항

> 본 섹션은 Speech 분리(FSM)와 Non-speech 이벤트 감지(Event Analyzer)를 **명확히 분리**하여 정의한다.
>
> * Speech FSM: 음성 구간의 **경계 판단(컷팅 목적)**
> * Event Analyzer: 비명·유리 파손 등 **사건(event) 해석 목적**

---

### 6.1 Audio Input Thread

**책임**

* 오디오 장치로부터 실시간 PCM 스트림 수집
* Ring Buffer에 write-only

**제약**

* 블로킹 금지
* 모델 실행 금지
* Queue 사용 금지

**오류 처리**

* 장치 오류 발생 시 내부 재시도 수행
* 재시도 횟수 초과 시 `AUDIO_FATAL` 이벤트 발생

---

### 6.2 Ring Buffer

**기능**

* 최근 N초 오디오 데이터 유지
* Timestamp 기반 read 지원

**요구사항**

* Thread-safe 또는 lock 최소화 구조
* overwrite 허용 (가장 오래된 데이터)

---

### 6.3 YAMNet SED Thread

**책임**

* Ring Buffer로부터 sliding window 오디오 읽기
* YAMNet 추론 수행
* Class별 score time-series 생성

**출력**

* SED score 메시지를 `sed_score_queue`로 전달

**제약**

* 오디오 write 금지
* FSM / Event Analyzer / KWS 직접 호출 금지

---

### 6.4 Speech FSM Thread (Speech / Silence FSM)

**책임**

* SED score history 분석
* Speech 시작 / 종료 판단
* Speech segment 추출 명령 생성

**FSM 기본 상태**

* IDLE
* SPEECH_CANDIDATE
* SPEECH_ACTIVE
* SILENCE_CANDIDATE

**출력**

* `segment_cmd_queue`에 `{start_ts, end_ts, type}` 명령 전송

---

### 6.5 Segment Extractor Thread (Speech)

**책임**

* FSM 명령 수신
* Ring Buffer에서 해당 구간 오디오 추출
* Speech segment 파일 생성

**파일 생성 규칙**

* `.tmp` 파일로 write 후 `rename()`
* 최종 확장자: `.wav`

**출력**

* ZeroMQ PUSH로 KWS 프로세스에 파일 경로 전달

---

### 6.6 Event Analyzer Thread (Non-speech SED)

**목적**

* Speech가 아닌 소리 이벤트를 감지하여 의미 있는 **사건(event)** 으로 해석한다.

**입력**

* YAMNet SED score stream (Speech FSM과 동일한 source)

**책임**

* SED score time-series smoothing / aggregation
* 이벤트별 rule 기반 분석
* 이벤트 발생 / 종료 판단

**예시 이벤트**

* Scream (비명)
* GlassBreak (유리 파손)
* Impact / Bang
* Alarm / Siren

**출력**

* `event_output_queue`로 이벤트 메시지 전달

```json
{
  "event": "GlassBreak",
  "score": 0.91,
  "timestamp": 456.78
}
```

**제약**

* 오디오 컷팅 ❌ (Speech FSM 전용 책임)
* 실시간 강제 ❌ (수백 ms 지연 허용)

---

### 6.7 ZeroMQ 연동 (KWS 알림)

**패턴**

* PUSH (Main Audio Process) → PULL (KWS Process)

**메시지 내용**

* speech segment 파일 경로
* 메타데이터 (timestamp, duration 등)

**역할**

* 파일 생성 이벤트 알림
* 데이터 자체 전달 ❌

---

### 6.8 Supervisor Thread (권장)

**책임**

* Audio Input Thread 상태 감시
* 시스템 이벤트 수신 (`AUDIO_ERROR`, `AUDIO_FATAL`)
* Graceful shutdown 판단

---

## 7. 오류 처리 및 종료 정책

### 오디오 장치 오류

* Audio Input Thread 내부에서 재시도
* Backoff 기반 retry
* 최대 retry 초과 시 시스템 중지

### 시스템 종료 방식

* 강제 종료 ❌
* Thread별 종료 플래그 전파
* Queue flush 또는 drop
* 파일 write 완료 후 종료

---

## 8. 비기능 요구사항

* 실시간 입력 지연 최소화
* 입력 스트림 보호 최우선
* KWS 지연/중단이 메인 파이프라인에 영향 없어야 함
* 디버깅 가능한 중간 산출물 유지 (speech wav)

---

## 9. UI (모니터링 / 제어) 요구사항

UI는 **Speech FSM 결과와 Non-speech Event Analyzer 결과를 모두 관측 가능**해야 한다.

* Speech FSM: speech / silence 상태 및 segment 생성 여부
* Event Analyzer: 비명, 유리 파손 등 이벤트 label 및 score

UI는 엔진 로직에 관여하지 않으며 **관측자(observer)** 역할만 수행한다.

---

## 10. 확장 고려사항 (Future Work)

* Event Analyzer rule 고도화
* 이벤트 간 상관관계 분석 (예: Impact + GlassBreak)
* UI 이벤트 히스토리 / 그래프 추가
* File IPC → Shared Memory 전환

---

## 11. 개발 방식

* VS Code + Copilot Agent 기반 개발
* Thread 단위로 모듈 분리
* 테스트 시 오디오 입력 mock 지원

---

## 12. 성공 기준 (Acceptance Criteria)

* 오디오 입력이 끊기지 않고 지속 동작
* Speech segment 안정적 생성
* Non-speech 이벤트 정상 탐지
* KWS 프로세스 중단 시에도 메인 프로세스 정상 동작
* 오디오 장치 오류 발생 시 재시도 후 정상 종료

---
