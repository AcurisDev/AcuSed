#!/bin/sh
# AcuSed 실행 — Ambarella CV72 (CCTV 제품 보드 · 개발보드). 설치 묶음 폴더 안에서 실행한다(make_bundle.sh).
#
#   ./run.sh              시작(= start). 터미널을 닫아도 엔진은 계속 돈다. 로그 /tmp/acused.log
#   ./run.sh stop         종료(graceful)
#   ./run.sh status       실행 여부·설정·주소
#   ./run.sh log          로그 따라 보기
#   ./run.sh fg           포그라운드 실행(Ctrl-C로 graceful) — 디버깅용
#   ./run.sh setup-audio  (개발보드) 묶음의 etc/asound.conf를 /etc에 설치 → DMIC Gain 생성·210 → alsactl store
#   ./run.sh open-port    방화벽에 웹 포트 ACCEPT만 넣는다(start·fg는 자동)
#
# 설정 파일(엔진 설정은 전부 여기 — GD-097):
#   - ipnc(카메라 앱)가 돌면 CCTV 제품 보드 → config.yaml: 플러그인 오디오 포트(G.711 µ-law 8kHz) 입력.
#     카메라 앱이 마이크를 독점하고 스피커와 snd_pcm_link로 묶어 ALSA로는 같이 열 수 없다(history 034).
#     믹서(DMIC Gain)는 카메라 앱이 정하므로 건드리지 않는다(카메라 웹에 볼륨 없음 — 크기는 config의 audio.gain, GD-102).
#     웹 설정 Codec은 G.711 ulaw · 8,000Hz.
#   - 아니면 개발보드 → config-devboard.yaml: ALSA dmic_gain 48kHz 2ch + DMIC Gain 210 고정(GD-091).
#   - CONFIG=파일 로 강제.
# 환경변수: PORT=8090(웹 모니터 포트 — 방화벽 열기·포트 검사에도 씀) · NAME="CCTV-01 · 회의실"(머리글 장치 이름)
#
# 웹 포트 8090: CCTV 제품 보드에선 8080을 카메라 분석 앱(vca_core_app)이 쓴다(2026-11-04 확인).
# 방화벽: 제품 보드의 iptables 규칙은 메모리에만 있어 재부팅하면 사라진다(루트 읽기 전용) → 시작할 때마다
#   INPUT에 "tcp dport PORT ACCEPT"를 넣는다(이미 있으면 그대로). 비밀번호를 여러 번 틀리면 보드의
#   fail2ban(/root/f2b)이 그 IP를 INPUT 맨 앞에서 DROP한다 — 이 규칙으로 풀리지 않는다.
# DMIC Gain 210(개발보드): 출고값 237은 조용한 방 -36dBFS로 과하고, 255는 바닥 -31dB·잡음을 "차량"으로 오인.
#   210(+25.1dB)에서 조용할 때 약 -46dBFS(2026-10-23). 게인은 잡음도 키우니 더 올리지 말고 스피커를 가깝게.
cd "$(dirname "$0")" || exit 1
# ssh로 들어오면 PATH에 /sbin·/usr/sbin이 빠져 있다(CCTV 제품 보드) → ip·iptables·alsactl을 못 찾는다.
PATH="$PATH:/sbin:/usr/sbin"; export PATH

DMIC_GAIN=210
PORT="${PORT:-8090}"
LOG=/tmp/acused.log
PIDFILE=/tmp/acused.pid

engine_pids() { pgrep -f '^\./acused --config' ; }

if [ -z "${CONFIG:-}" ]; then
  if pidof ipnc >/dev/null 2>&1; then CONFIG=config.yaml; else CONFIG=config-devboard.yaml; fi
fi
devboard() { grep -q '^  source: device' "$CONFIG" 2>/dev/null; }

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

iptables_bin() {
  for p in /usr/sbin/iptables /sbin/iptables "$(command -v iptables 2>/dev/null)"; do
    [ -n "$p" ] && [ -x "$p" ] && { echo "$p"; return 0; }
  done
  return 1
}

open_port() {
  ipt=$(iptables_bin) || { echo "firewall: iptables 없음 — 건너뜀"; return 0; }
  if "$ipt" -C INPUT -p tcp --dport "$PORT" -j ACCEPT 2>/dev/null; then
    echo "firewall: tcp $PORT 이미 열림"
  elif "$ipt" -I INPUT -p tcp --dport "$PORT" -j ACCEPT 2>/dev/null; then
    echo "firewall: tcp $PORT 열기(INPUT ACCEPT)"
  else
    echo "warn: 방화벽 규칙 추가 실패 — 바깥에서 모니터가 안 열리면 확인(계속 진행)"
  fi
}

check_port() {
  # 기존 엔진을 정리한 뒤에도 PORT를 누가 쓰고 있으면 엔진 웹 서버가 못 뜬다.
  if netstat -lnt 2>/dev/null | grep -q -E "[:.]$PORT[[:space:]].*LISTEN"; then
    echo "error: 포트 $PORT를 다른 프로그램이 쓰고 있음 — 다른 포트로: PORT=8091 ./run.sh"
    return 1
  fi
}

has_dmic_pcm() { grep -q '^pcm\.dmic_gain' /etc/asound.conf 2>/dev/null; }

setup_audio() {
  [ -f etc/asound.conf ] || { echo "error: 묶음에 etc/asound.conf가 없음"; return 1; }
  if cmp -s etc/asound.conf /etc/asound.conf; then
    echo "/etc/asound.conf: 이미 같은 내용"
  else
    if [ -e /etc/asound.conf ]; then
      bak="/etc/asound.conf.bak.$(date +%Y%m%d%H%M%S)"
      cp /etc/asound.conf "$bak" || { echo "error: 기존 파일 백업 실패"; return 1; }
      echo "기존 /etc/asound.conf → $bak"
    fi
    cp etc/asound.conf /etc/asound.conf || { echo "error: /etc/asound.conf 쓰기 실패(읽기 전용 파일시스템?)"; return 1; }
    echo "/etc/asound.conf 설치"
  fi
  set_mixer
  alsactl store 2>/dev/null && echo "alsactl store: 재부팅 후 DMIC Gain 복원" || echo "warn: alsactl store 실패(실행할 때마다 run.sh가 다시 설정하므로 동작에는 지장 없음)"
}

check_files() {
  ok=1
  for f in ./acused "$CONFIG" rules/detect.yaml; do
    [ -e "$f" ] || { echo "error: 파일 없음 — $f"; ok=0; }
  done
  [ $ok = 1 ] || return 1
  ./acused --config "$CONFIG" --print-config > /dev/null || { echo "error: 설정 파일 오류 — $CONFIG"; return 1; }
  if devboard && ! has_dmic_pcm; then
    echo "error: /etc/asound.conf에 dmic_gain이 없음 — 마이크 게인이 빠져 소리가 아주 작게 들어간다. 먼저: ./run.sh setup-audio"
    return 1
  fi
}

prepare() {
  check_files || exit 1
  stop_engine
  check_port || exit 1
  open_port
  if devboard; then set_mixer; fi
  echo "설정: $CONFIG ($(sed -n 's/^  source: \([a-z]*\).*/\1/p' "$CONFIG" | head -1) 입력) · 웹 :$PORT"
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

MODE="${1:-start}"
# 엔진 명령줄(start·fg 공통). NAME은 공백이 있을 수 있어 set --로 그대로 넘긴다.
set -- ./acused --config "$CONFIG" --web ":$PORT"
[ -n "${NAME:-}" ] && set -- "$@" --name "$NAME"

case "$MODE" in
  start|web|"")
    prepare
    # setsid + nohup: 터미널(ssh·USB 시리얼)을 닫아도 SIGHUP으로 죽지 않는다.
    setsid nohup "$@" > "$LOG" 2>&1 < /dev/null &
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
    echo "$(tr '\0' ' ' < /proc/$(echo $pids | cut -d' ' -f1)/cmdline)"
    grep -m1 "acused\[.*시작" "$LOG" 2>/dev/null | cut -c1-200
    echo "DMIC Gain $(amixer -c 0 cget name='DMIC Gain' 2>/dev/null | sed -n 's/.*: values=//p') · RSS $(grep VmRSS /proc/$(echo $pids | cut -d' ' -f1)/status | tr -s ' ' | cut -d' ' -f2-)"
    ;;
  log)
    tail -f "$LOG"
    ;;
  fg)
    prepare
    exec "$@"
    ;;
  setup-audio)
    setup_audio || exit 1
    ;;
  open-port)
    open_port
    ;;
  *)
    echo "사용: ./run.sh [start|stop|status|log|fg|setup-audio|open-port]"; exit 2
    ;;
esac
