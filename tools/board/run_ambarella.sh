#!/bin/sh
# Ambarella CV72 보드에서 SIREN 엔진 + 웹 모니터 실행 (028 보드 실측 기준 설정).
# 설치 위치: /mnt/data/siren (루트 파티션은 여유 22MB뿐이라 쓰지 않는다)
#   acu-sed (go_port/bin/acu-sed-linux-arm64-full 복사본) · models/ · configs/event_detection.yaml
# ORT: 예전 Python 가상환경의 onnxruntime 1.25.1 라이브러리를 그대로 쓴다(엔진은 API 22 요청 → 하위호환).
# 오디오: PulseAudio가 돌고 있어 자동 백엔드면 /etc/asound.conf의 dmic_gain softvol을 건너뛴다
#   → --capture-backend alsa (기본 장치 = dmic_gain). DMIC는 2채널 고정(L=R 동일).
#
# 사용(데모는 ./run.sh 하나면 된다 — 기존 엔진 정리 → 믹서 고정 → 백그라운드 시작 → 웹 응답 확인 → 주소 출력):
#   ./run.sh          시작(= start, web). 터미널을 닫아도 엔진은 계속 돈다. 로그 /tmp/siren.log
#   ./run.sh stop     종료(graceful)
#   ./run.sh status   실행 여부·설정·주소
#   ./run.sh log      로그 따라 보기(Ctrl-C는 로그 보기만 끝낸다)
#   ./run.sh fg       포그라운드 실행(Ctrl-C로 graceful 종료) — 디버깅용
# 시험용 환경변수(데모에는 쓰지 않는다 — 기본값이 데모 설정):
#   NORM=0 정규화 끄기 · RATE=16000 캡처 속도 · GAIN=1.5 소프트웨어 게인 · PORT=8080 · NAME="CCTV-01 · 회의실"
#
# 데모 설정 근거:
# - 정규화 켬(029 후속): 소리가 바닥보다 클 때만 모델 입력을 목표 음량으로 키운다. 보드 비교에서 켠 쪽이 더 좋았다
#   (2026-10-23). 대가: 폭죽 효과음을 총성으로 보는 경우가 생길 수 있다(실측 2회).
# - 캡처 48kHz: 16kHz로 받으면 ALSA plug의 단순 변환이 고음을 접어 총성이 "헤어드라이어·믹서기"로 들렸다(2026-10-23).
#   엔진 리샘플러(128탭)로 내린다.
# - 믹서: DMIC Gain(0~255 · 한 칸 ≈ 0.31dB)은 210(+25.1dB)으로 **고정** — 실행할 때마다 다시 써서 저장값·수동 조작에
#   흔들리지 않게 한다. 바꾸려면 아래 DMIC_GAIN을 고친다. 보드 믹서 컨트롤은 이것 하나뿐.
#   근거(2026-10-21 실측): 출고값 237(+33.5dB)은 조용한 방 -36dBFS·말소리 피크 -4dBFS로 과함
#   (음량 기준 -55/-60dB가 무력화되고 큰 소리는 클리핑). 189에서 조용한 방 -51dBFS·피크 -40dBFS.
#   2026-10-23 사용자 요청으로 200, 보드 실측 후 210: 조용할 때 약 -46dBFS. 스피커 총성은 피크 -10dB 근처에서 잡힘
#   — 게인은 잡음도 같이 키우므로(255에서 바닥 -31dB·잡음을 "차량"으로 오인) 더 키우지 말고 스피커를 가깝게/크게.
cd "$(dirname "$0")" || exit 1

DMIC_GAIN=210
PORT="${PORT:-8080}"
LOG=/tmp/siren.log
PIDFILE=/tmp/siren.pid

engine_pids() { pgrep -f '^\./acu-sed' ; }

board_ip() { ip -4 -o addr show scope global 2>/dev/null | sed -n 's/.* inet \([0-9.]*\)\/.*/\1/p' | head -1; }

stop_engine() {
  pids=$(engine_pids)
  [ -z "$pids" ] && return 0
  echo "기존 엔진 종료 중(pid $(echo $pids))..."
  kill -INT $pids 2>/dev/null
  i=0
  while [ $i -lt 10 ] && [ -n "$(engine_pids)" ]; do sleep 1; i=$((i + 1)); done
  if [ -n "$(engine_pids)" ]; then
    # graceful 종료가 10초 안에 안 끝나면 포트·마이크를 놓지 못해 새 엔진이 못 뜬다 — 마지막 수단.
    echo "warn: 10초 안에 안 끝나 강제 종료"
    kill -KILL $(engine_pids) 2>/dev/null
    sleep 1
  fi
  rm -f "$PIDFILE"
}

set_mixer() {
  # DMIC Gain(softvol) 컨트롤은 dmic_gain PCM을 한 번 열어야 생긴다(CPRO SW팀 안내 절차 2단계).
  # 재부팅 후엔 alsactl이 저장값으로 복원하지만, 상태 파일이 없거나 새 펌웨어면 없을 수 있어 직접 만든다.
  if ! amixer -c 0 sget "DMIC Gain" >/dev/null 2>&1; then
    arecord -D dmic_gain -d 1 -f S16_LE -r 16000 -c 2 /dev/null >/dev/null 2>&1
  fi
  amixer -c 0 cset name='DMIC Gain' "$DMIC_GAIN,$DMIC_GAIN" >/dev/null 2>&1
  got=$(amixer -c 0 cget name='DMIC Gain' 2>/dev/null | sed -n 's/.*: values=//p')
  if [ "$got" = "$DMIC_GAIN,$DMIC_GAIN" ]; then
    echo "mixer: DMIC Gain $DMIC_GAIN (+25.1dB)"
  else
    echo "warn: DMIC Gain 고정 실패 — 현재 값 '${got:-없음}' (계속 진행)"
  fi
}

check_files() {
  export ORT_DYLIB_PATH="${ORT_DYLIB_PATH:-/mnt/data/venvs/acu_sed/lib64/python3.12/site-packages/onnxruntime/capi/libonnxruntime.so.1.25.1}"
  ok=1
  for f in ./acu-sed "$ORT_DYLIB_PATH" configs/event_detection.yaml models/model_fixed_b1_15360.onnx \
    models/yamnet_class_map.csv models/scream_head_v1.onnx models/iitp_model.onnx models/iitp_model.labels.json; do
    [ -e "$f" ] || { echo "error: 파일 없음 — $f"; ok=0; }
  done
  [ $ok = 1 ]
}

print_settings() {
  if [ "${NORM:-1}" = "0" ]; then n="꺼짐(NORM=0)"; else n="켜짐"; fi
  echo "설정: 정규화 $n · 캡처 ${RATE:-48000}Hz · 소프트웨어 게인 ${GAIN:-1.0} · 사이렌/총성 검출기·복합 사건 켜짐"
}

wait_ready() {
  # 웹 모니터가 응답하면 준비 완료. 모델 로딩 포함 보통 수 초.
  # 생존 확인은 띄운 PID로 — 막 띄운 순간엔 이름이 아직 "setsid nohup ..."이라 engine_pids로는 안 잡힌다.
  i=0
  while [ $i -lt 30 ]; do
    if ! kill -0 "$1" 2>/dev/null; then
      echo "error: 엔진이 시작 중 종료됨 — 로그 마지막:"; tail -n 20 "$LOG"; return 1
    fi
    if curl -s -o /dev/null --max-time 1 "http://127.0.0.1:$PORT/"; then return 0; fi
    sleep 1; i=$((i + 1))
  done
  echo "error: 30초 안에 웹 모니터가 응답하지 않음 — 로그 마지막:"; tail -n 20 "$LOG"; return 1
}

# 엔진 명령줄(start·fg 공통). 모드를 먼저 저장하고 위치 인자를 엔진 인자로 쓴다.
MODE="${1:-start}"
NORM_FLAG="--normalize"; [ "${NORM:-1}" = "0" ] && NORM_FLAG=""
set -- ./acu-sed --source live --capture-backend alsa --capture-rate "${RATE:-48000}" --capture-channels 2 \
  --mic-gain "${GAIN:-1.0}" \
  --backend onnx --model models/model_fixed_b1_15360.onnx --class-map models/yamnet_class_map.csv \
  --config configs/event_detection.yaml --expected-num-samples 15360 --force-batch-dim --aggregation max \
  --ring-buffer-seconds 13 --scream-head models/scream_head_v1.onnx --siren-dsp --composite --gun-impulse $NORM_FLAG \
  --enable-speech-fsm --segment-dir /tmp/siren_segs \
  --enable-asr --asr-backend onnx --asr-model models/iitp_model.onnx --asr-labels models/iitp_model.labels.json \
  --web ":$PORT" --web-name "${NAME:-CV72 데모 보드}" --log-events

case "$MODE" in
  start|web|"")
    check_files || exit 1
    stop_engine
    set_mixer
    print_settings
    # setsid + nohup: 터미널(ssh·USB 시리얼)을 닫아도 SIGHUP으로 죽지 않는다.
    setsid nohup "$@" \
      > "$LOG" 2>&1 < /dev/null &
    echo $! > "$PIDFILE"
    if wait_ready $!; then
      echo "실행 중(pid $(engine_pids | head -1)) — 모니터: http://$(board_ip):$PORT/"
      echo "종료: ./run.sh stop · 로그: ./run.sh log"
    else
      exit 1
    fi
    ;;
  stop)
    if [ -z "$(engine_pids)" ]; then echo "실행 중인 엔진 없음"; else stop_engine; echo "종료됨"; fi
    ;;
  status)
    pids=$(engine_pids)
    if [ -z "$pids" ]; then echo "엔진 꺼짐"; exit 1; fi
    echo "엔진 실행 중(pid $(echo $pids)) — 모니터: http://$(board_ip):$PORT/"
    cmd=$(tr '\0' ' ' < /proc/$(echo $pids | cut -d' ' -f1)/cmdline)
    case "$cmd" in *--normalize*) n="켜짐" ;; *) n="꺼짐" ;; esac
    echo "정규화 $n · $(echo "$cmd" | grep -o -- '--capture-rate [0-9]*') · DMIC Gain $(amixer -c 0 cget name='DMIC Gain' 2>/dev/null | sed -n 's/.*: values=//p')"
    ;;
  log)
    tail -f "$LOG"
    ;;
  fg)
    check_files || exit 1
    stop_engine
    set_mixer
    print_settings
    exec "$@"
    ;;
  *)
    echo "사용: ./run.sh [start|stop|status|log|fg]"; exit 2
    ;;
esac
