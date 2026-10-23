#!/bin/sh
# Ambarella CV72 보드에서 SIREN 엔진 + 웹 모니터 실행 (027 보드 실측 기준 설정).
# 설치 위치: /mnt/data/siren (루트 파티션은 여유 22MB뿐이라 쓰지 않는다)
#   acu-sed (go_port/bin/acu-sed-linux-arm64-full 복사본) · models/ · configs/event_detection.yaml
# ORT: 예전 Python 가상환경의 onnxruntime 1.25.1 라이브러리를 그대로 쓴다(엔진은 API 22 요청 → 하위호환).
# 오디오: PulseAudio가 돌고 있어 자동 백엔드면 /etc/asound.conf의 dmic_gain(+33dB softvol)을 건너뛴다
#   → --capture-backend alsa (기본 장치 = dmic_gain). DMIC는 2채널 고정, 16kHz 직접 지원.
# 사용: ./run.sh            (포그라운드, Ctrl-C로 graceful 종료)
#       NAME="CCTV-01 · 회의실" GAIN=1.5 PORT=8080 ./run.sh
#       BG=1 ./run.sh       (백그라운드, 로그 /tmp/siren.log)
#       NORM=0 ./run.sh     (모델 입력 정규화 끄기, 기본 켬)
#       RATE=16000 ./run.sh (캡처 속도. 기본 48000 — 16000으로 받으면 ALSA plug의 단순 변환이 고음을 접어
#                            총성이 "헤어드라이어·믹서기"로 들렸다(2026-10-23). 엔진 리샘플러(128탭)로 내린다)
# 믹서: DMIC Gain(0~255 · 한 칸 ≈ 0.31dB)은 210(+25.1dB)으로 **고정** — 실행할 때마다 다시 써서 저장값·수동 조작에
#   흔들리지 않게 한다(보드 비교 시험의 기준값). 바꾸려면 아래 DMIC_GAIN을 고친다. 보드 믹서 컨트롤은 이것 하나뿐.
# 게인 근거(2026-10-21 실측): 출고값 237(+33.5dB)은 조용한 방 -36dBFS·말소리 피크 -4dBFS로 과함
#   (음량 기준 -55/-60dB가 무력화되고 큰 소리는 클리핑). 189에서 조용한 방 -51dBFS·피크 -40dBFS.
#   2026-10-23 사용자 요청으로 200, 보드 실측 후 210(+25.1dB): 조용할 때 약 -46dBFS. 스피커 총성은 피크 -10dB 근처에서 잡힘
#   — 게인은 잡음도 같이 키우므로(255에서 바닥 -31dB·잡음을 "차량"으로 오인) 더 키우지 말고 스피커를 가깝게/크게.
cd "$(dirname "$0")" || exit 1
# DMIC Gain(softvol) 컨트롤은 dmic_gain PCM을 한 번 열어야 생긴다(CPRO SW팀 안내 절차 2단계).
# 재부팅 후엔 alsactl이 저장값으로 복원하지만, 상태 파일이 없거나 새 펌웨어면 없을 수 있어 직접 만든다.
if ! amixer -c 0 sget "DMIC Gain" >/dev/null 2>&1; then
  arecord -D dmic_gain -d 1 -f S16_LE -r 16000 -c 2 /dev/null >/dev/null 2>&1
fi
DMIC_GAIN=210
amixer -c 0 cset name='DMIC Gain' "$DMIC_GAIN,$DMIC_GAIN" >/dev/null 2>&1
got=$(amixer -c 0 cget name='DMIC Gain' 2>/dev/null | sed -n 's/.*: values=//p')
if [ "$got" = "$DMIC_GAIN,$DMIC_GAIN" ]; then
  echo "mixer: DMIC Gain $DMIC_GAIN (+25.1dB)"
else
  echo "warn: DMIC Gain 고정 실패 — 현재 값 '${got:-없음}' (계속 진행)"
fi
# 정규화(029 후속): 소리가 바닥보다 클 때만 모델 입력을 목표 음량으로 키운다 — 스피커 재생처럼 작은 소리 인식 ↑.
#   NORM=0 ./run.sh 로 끈다. 대가: 폭죽 효과음을 총성으로 보는 경우가 생길 수 있다(실측 2회).
NORM_FLAG="--normalize"; [ "${NORM:-1}" = "0" ] && NORM_FLAG=""
export ORT_DYLIB_PATH="${ORT_DYLIB_PATH:-/mnt/data/venvs/acu_sed/lib64/python3.12/site-packages/onnxruntime/capi/libonnxruntime.so.1.25.1}"
set -- ./acu-sed --source live --capture-backend alsa --capture-rate "${RATE:-48000}" --capture-channels 2 \
  --mic-gain "${GAIN:-1.0}" \
  --backend onnx --model models/model_fixed_b1_15360.onnx --class-map models/yamnet_class_map.csv \
  --config configs/event_detection.yaml --expected-num-samples 15360 --force-batch-dim --aggregation max \
  --ring-buffer-seconds 13 --scream-head models/scream_head_v1.onnx --siren-dsp --composite --gun-impulse $NORM_FLAG \
  --enable-speech-fsm --segment-dir /tmp/siren_segs \
  --enable-asr --asr-backend onnx --asr-model models/iitp_model.onnx --asr-labels models/iitp_model.labels.json \
  --web ":${PORT:-8080}" --web-name "${NAME:-CV72 데모 보드}" --log-events
if [ "${BG:-0}" != "0" ]; then
  nohup "$@" > /tmp/siren.log 2>&1 &
  echo "started pid $! — log: /tmp/siren.log, monitor: http://<board-ip>:${PORT:-8080}/"
else
  exec "$@"
fi
