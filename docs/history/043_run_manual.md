# 043 — 플러그인 패키지 만들기·설치 매뉴얼(docs/cpro/run_manual.md) + 0.1.1 서명 기록

> 실행: 2026-11-30. 프롬프트 파일 없이 대화에서 진행. 문서만 — 코드·결정 변경 없음.
> 앞 작업: [history/042](042_live_audio_monitor.md)(원음 듣기, 0.1.1 준비).

## 한 일

- 사용자가 0.1.1을 직접 서명(passphrase)했다 → `plugin-acuris_sed-V0.1.1-20261130.enc`(26,869,467 B, md5 `520aeee118909f0372e8ebc1b7eaa82e`), `enc2_verify` → `OK vendor 1001 (acuris)`, manifest version 0.1.1 확인.
  - 참고: SDK `enc2_pack`에는 passphrase를 파일·환경변수로 받는 옵션이 없다(usage: `-k -c -i -s -S -n -v -p [-d]`) → 서명은 사람이 터미널에서 입력한다.
- 사용자 요청("패키지 만드는 법 docs/cpro에 run_manual로")에 따라 **[docs/cpro/run_manual.md](../cpro/run_manual.md)** 작성(저장소 문서 형식에 맞춰 Markdown):
  한눈에 보기 · 빌드 PC 준비(Go·툴체인·SDK·키·자산 md5) · 패키지 내용 바꾸는 곳(버전·설정·규칙·이름·startapp, 제품 전 live_audio·8090 끄기) · 만들기(한 번에 / NOSIGN 후 BIN= 서명, 출력 단계별 설명, 결과물, 재검증) · 카메라 설치(맥으로 가져오기·업로드·시작·확인·업데이트 시 config·logs 사라짐·제거) · 문제 해결 표 · 패키지 기록(0.1.0·0.1.1 md5).

## 변경 파일

- `docs/cpro/run_manual.md`(신규), `docs/history/043_run_manual.md`, `docs/impl_history.md`, `docs/handoff.md`

## 검증

- 문서만. 코드 게이트는 042 커밋(`23da45e`) 기준 green 그대로.

## 다음 할 일

- 0.1.1 카메라 업데이트 → 8090 원음 듣기로 샘플레이트·원음 RMS/피크·빠짐 확인 → 게인(카메라 입력 볼륨 또는 `audio.gain`) 결정.
