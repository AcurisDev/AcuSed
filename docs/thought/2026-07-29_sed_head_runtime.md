# SED Head — 실시간 버퍼 I/O & 오퍼레이션

> 작성 2026-07-29 · 상태: 설계 검토 (구현 전, 계약 미승인)
> YAMNet을 동결 추출기로 두고 그 뒤에 얕은 head를 얹었을 때, 매 홉마다 실제로 무슨 일이 일어나는가.

## 0. 전제 상수

| 항목 | 값 | 비고 |
|---|---|---|
| sample rate | 16 kHz | 기존 계약 불변 |
| window | 0.96 s = 15360 samp | YAMNet 패치 96×64 log-mel |
| hop | 0.48 s = 7680 samp | 인접 프레임 50% 중첩 |
| K (head 컨텍스트 프레임 수) | 5 | trailing |
| head 컨텍스트 길이 | **2.88 s** | `(K−1)×0.48 + 0.96` |
| feature | 1024 ⊕ 521 = **1545** | embedding ⊕ score concat |
| EmbRing 크기 | 5 × 1545 × 4 B ≈ **31 KB** | float32 |
| head 규모 | ~200k param, < 0.1 ms/hop | 0.48 s 예산 대비 무시 가능 |

> **정정 기록.** 이전 논의에서 K=5를 "2.4초 컨텍스트"라고 적었으나 계산 오류다.
> 2.4 s는 K=4에 해당한다. K=5는 2.88 s이며, 이 값은 링 깊이와 학습 윈도우가
> 반드시 일치해야 하는 값이므로 아래 전 구간에서 2.88 s로 통일한다.

---

## 1. 홉 사이클 — 버퍼 I/O 시퀀스

0.48초마다 정확히 이 순서가 반복된다. head는 별도 스레드도 별도 타이밍도 없이 YAMNet과
같은 박자에 얹힌다. hop k−1과 hop k를 나란히 놓아 링버퍼의 push/evict가 보이게 했다.

```mermaid
sequenceDiagram
    autonumber
    participant CAP as Capture<br/>16k mono f32
    participant ARB as AudioRing
    participant YN as YAMNet ONNX
    participant ERB as EmbRing<br/>K=5
    participant HD as Head
    participant DET as Detect FSM

    rect rgb(237,242,252)
    Note over CAP,DET: hop k−1 · stream_ts = 0.48(k−1)
    CAP->>ARB: write(0.48s = 7680 samp)
    ARB->>YN: read window(0.96s) · 비파괴
    YN->>ERB: push feat[1545]
    ERB->>HD: stack[5 × 1545]
    HD->>DET: head[5]
    YN->>DET: score[521]
    end

    rect rgb(233,248,239)
    Note over CAP,DET: hop k · +0.48s
    CAP->>ARB: write(0.48s)
    ARB->>YN: read window(0.96s)<br/>앞 창과 50% 중첩
    YN->>YN: forward · 3.7M param
    YN->>ERB: push feat_k = emb[1024] ⊕ score[521]
    ERB->>ERB: evict feat_(k−5)
    Note right of ERB: ring = [k−4, k−3, k−2, k−1, k]
    ERB->>HD: stack[5 × 1545] · trailing
    HD->>HD: proj 1545→128 · conv1d(k=3) · max+mean pool
    HD->>DET: __scream_head__ 외 4종 (sigmoid)
    YN->>DET: score[521]
    DET->>DET: EMA → peak-hold → per-class FSM<br/>→ category → aggregate severity
    end
```

**불변식.** 위 5·6번 화살표(`__scream_head__` 계열)가 YAML에 선언되지 않으면 경로는 오늘과
완전히 동일하다. 선언되지 않은 스코어 벡터는 `[521]` 그대로이고, detect 층은 라벨이 하나
늘었는지조차 모른다 — bit-identical. `__loud_unknown__` 선례(GD-070 패턴)와 같은 구조다.

---

## 2. 시간축 — 윈도우 중첩과 head 컨텍스트

각 프레임은 0.96초를 보고 0.48초씩 전진하므로 인접 프레임은 절반이 겹친다.
K=5개 프레임이 실제로 덮는 오디오 길이는 `(5−1)×0.48 + 0.96 = 2.88 s`이다.

```
                   4.0  4.5  5.0  5.5  6.0  6.5  7.0  7.5  8.0   t(s)
                   |....|....|....|....|....|....|....|....|
실제 비명                          ##########
                                  5.60    6.60

k=9   4.32-5.28    ...++++++++++
k=10  4.80-5.76    ........##########
k=11  5.28-6.24    .............##########
k=12  5.76-6.72    ..................##########   <- 유일하게 임계 통과
k=13  6.24-7.20    ......................##########
k=14  6.72-7.68    ...........................##########

head 컨텍스트      [========== K=5 · 4.80 - 7.68 = 2.88 s ==========]
판정 emit                                                     ^ t=7.68
hop                ....|....|  <- 새 정보는 매 홉 0.48 s 만큼만 들어온다
```

**지연 예산.** trailing 창이라 추가 지연은 0이지만, 판정이 실제 비명 시작(5.60 s)보다
늦게 확신에 도달한다. 여기에 detect FSM의 `onset_hold` · `emergency_confirm_steps`가 더
붙으므로, `__scream_head__`에는 원시 YAMNet 라벨보다 **짧은 hold와 큰 `ema_alpha`** 를 줘야
지연이 중복으로 쌓이지 않는다. head가 이미 2.88초를 적분해 놓았기 때문이다 (이중 평활화 회피).

---

## 3. head가 실제로 보는 것 — 라벨 궤적

같은 하나의 비명이 창 위치에 따라 다른 소리로 보인다. 어느 프레임도 단독으로는 확신을 주지
못하지만, 다섯 개를 한꺼번에 보면 **변화의 모양**이 남는다. head는 이 궤적을 특징으로 쓴다.

| frame | t (s) | YAMNet 상위 라벨 (원시 sigmoid) | 단독 판정 |
|---|---|---|---|
| k=10 | 4.80 | `Speech 0.42` · `Inside 0.31` | 미달 |
| k=11 | 5.28 | `Shout 0.28` · `Screaming 0.22` | 미달 |
| **k=12** | 5.76 | **`Screaming 0.51` · `Yell 0.44`** | **1프레임만 통과** |
| k=13 | 6.24 | `Yell 0.38` · `Screaming 0.35` · `Children shouting 0.30` | 미달 |
| k=14 | 6.72 | `Speech 0.29` · `Screaming 0.19` | 미달 |

###### **임계값만으로는 못 푸는 이유.** 낮추면 k=11·k=13·k=14가 전부 오탐 채널이 되고, 유지하면

k=12 한 프레임만 스치고 끝난다. GD-073에서 임계값 가설 셋이 모두 기각된 것과 같은 모양이다.

**head가 푸는 방식.** Speech → Shout → *급상승* → Yell → Speech 라는 상승·첨두·하강 궤적
자체가 입력이다. TV 환호는 완만히 올라 오래 유지되고, 웃음은 주기적으로 진동한다.
정적 스냅샷에서는 같지만 궤적에서는 다르다.

---

## 4. 데이터 형상 흐름

텐서 차원과 버퍼 용량. 링버퍼는 31 KB, head는 20만 파라미터로 YAMNet(3.7M) 옆에서
무시할 수준이다.

```mermaid
flowchart LR
    A["오디오 윈도우<br/>15360 samp<br/>0.96s @ 16k"] --> B["YAMNet ONNX<br/>3.7M param"]
    B --> C["score<br/>[521]"]
    B --> D["embed<br/>[1024]<br/><i>graph.output 추가</i>"]
    C --> E["concat<br/>[1545]"]
    D --> E
    E --> F[("EmbRing K=5<br/>5 × 1545 × 4B<br/>≈ 31 KB")]
    F --> G["stack<br/>[5 × 1545]"]
    G --> H["Head<br/>proj → conv1d → pool<br/>~200k param · &lt;0.1ms"]
    H --> I["head score<br/>[5] sigmoid<br/>+ 온도 스케일링"]
    C --> J["ScoreVector<br/>[521 + 5]"]
    I --> J
    J --> K["Detect 3-layer FSM<br/>변경 없음"]

    style D fill:#dbeafe,stroke:#2563eb
    style F fill:#ede9fe,stroke:#7c3aed
    style H fill:#ede9fe,stroke:#7c3aed
    style I fill:#ede9fe,stroke:#7c3aed
    style K fill:#d1fae5,stroke:#059669
```

전제 조건 하나: 현재 ONNX가 TF Hub YAMNet에서 변환된 것이어야 1024-d embedding을
`graph.output`에 추가해 꺼낼 수 있다. 불가하면 score[521] 단독 탭으로 축소되며
성능 상한이 내려간다. **확인 필요 항목.**

head 출력은 5종 멀티라벨 sigmoid: `scream / shout_yell / cry_sob / laugh / cheer_applause`.
온도 스케일링(Platt) 으로 YAMNet 스코어 스케일에 맞춰야 기존 idle/onset/active/decay
임계 사다리를 그대로 재사용할 수 있다.

---

## 5. 링버퍼 상태 — 콜드 스타트

임베딩 링은 상태다. 골든 테스트 재현을 위해 워밍업 처리가 결정론적으로 못박혀 있어야 한다.
제로 패딩이나 첫 프레임 복제는 시작 순간에 가짜 궤적을 만들어 초기 오탐을 유발하므로,
억제가 맞다.

```mermaid
stateDiagram-v2
    [*] --> WARMUP : stream start<br/>ring.reset()
    WARMUP --> WARMUP : push feat · count &lt; 5<br/>head 출력 = 0 (억제)
    WARMUP --> READY : count == 5<br/>t ≈ 2.88 s
    READY --> READY : push + evict<br/>head forward · 매 0.48s
    READY --> WARMUP : ctx cancel<br/>stream restart
```

**가장 흔한 버그.** 학습 시 MIL 슬라이딩 창 구성이 런타임과 한 글자라도 다르면 — K값,
trailing/centered, 스트라이드, 워밍업 처리 — 오프라인 지표는 정상인데 실기기에서만 조용히
나빠진다. 에러도 로그도 남지 않는다. 학습 코드(Python)와 Go 런타임이 **같은 창 규격**을
공유해야 하며, 그 규격은 이 문서의 §0 표를 단일 출처로 삼는다.

---

## 6. trailing vs centered

| 창 배치 | 프레임 범위 | 추가 지연 | 특성 | 권장 |
|---|---|---|---|---|
| **Trailing** | k−4 … k | 0 s | 사건 시작 시점엔 sustain을 아직 못 들음. 실제 반응은 onset 후 0.5–1 s | ✔ 채택 |
| **Centered** | k−2 … k+2 | +0.96 s | decay까지 봐서 정확도는 높음. 기존 FSM 확정 지연 위에 중첩되어 체감이 느려짐 | 미채택 |

---

## 7. 남은 확인 항목

1. CM3 보드가 RK3566인가 RK3568인가 — 0.48 s 케이던스에서 head를 얹을 NPU 여유(0.8 vs 1 TOPS) 판단용.
2. 현재 ONNX가 TF Hub YAMNet 변환본인가 — 1024-d embedding 출력 복원 가능 여부.
3. head 도입에 대한 (A)(B)(C) 계약 초안 작성 여부 — Python 원본이 없는 신규 설계이므로 구현 전 승인 필요.
4. 제품 지표를 mAP가 아니라 **목표 recall에서의 시간당 오경보(FA/hour)** · event-level F1(collar) · PSDS 로 전환. GD-069 베이스라인을 이 지표 위에 세울 것.

---

*PyToGo · SED head runtime — 16 kHz / 0.96 s window / 0.48 s hop / K=5 (2.88 s context) ·
기존 `stream_ts` 타임베이스와 RingBuffer 계약 불변*
