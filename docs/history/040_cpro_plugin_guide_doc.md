# 040 — CPRO Ambarella 플러그인 정리 문서(docs/cpro)

> 실행: 2026-11-27. 프롬프트 파일 없이 대화에서 진행. 문서만 — 코드·결정 변경 없음, 하드웨어 미사용.
> 앞 작업: [history/039](039_compass_audio_source.md)(Compass 오디오 입력, GD-099).

## 한 일

- 사용자 요청("cpro 암바렐라 진행한 내용을 docs/cpro에 요약 — 어떻게 구현했는지, 패키징 방법·룰")에 따라 **[docs/cpro/2026-11-27-cpro-ambarella-plugin-guide.md](../cpro/2026-11-27-cpro-ambarella-plugin-guide.md)** 작성. 한 문서로 콜드 스타트 복원이 되게:
  1. 요약·경과(ipnc 8k → 인식률 저하 → CPRO 플러그인 SDK v1.3.0)·단계별 상태표
  2. 개발 환경(WSL 빌드 머신 `/home/dev/project/cpro` 폴더 지도, 툴체인·Go·인증서·보드 접속)
  3. Compass SDK 요점(서비스 표, 공통 규칙, compass_audio·compass_event 동작)
  4. AcuSed 구현(cgo 한 바이너리 근거·구조도·파일 표·입력 계약 표·빌드·설정)
  5. **패키징 규칙**: 펌웨어 설치·부팅·시작 흐름(`setup.sh` 복사 목록 7개, `post_startup.sh`는 `<status>running`일 때만 자동 시작, `startapp.sh` = start-stop-daemon·SIGTERM), 지켜야 할 것 표(이름·APPNAME·버전·패키지 파일명·쓰기 위치·라이브러리·웹 탭·이벤트), 서명·검증 절차, AcuSed 패키지 구성 계획
  6. 남은 일·정할 것(보드 확인, 이름·버전·8090, 이벤트 단위)
- 사실 근거: SDK `README.md`·`vendor_kit/README.md`·헤더·`install/default_plugin/*`(039에서 읽음), 보드 조사 문서 §6, history 034·039.

## 변경 파일

- `docs/cpro/2026-11-27-cpro-ambarella-plugin-guide.md`(신규)
- `docs/history/040_cpro_plugin_guide_doc.md`(이 파일), `docs/impl_history.md`(인덱스), `docs/handoff.md`(현재 상태)

## 검증

- 문서만 바꿨다. 코드 게이트는 039 커밋(`174b38c`) 기준 green 그대로.

## 결정

- 없음(GD-099 그대로). 문서 §6의 미정 항목은 사용자 결정 대기.

## 다음 할 일

- 사용자 결정: 플러그인 이름 · 첫 버전 · 8090 모니터 on/off → `platforms/ambarella/plugin/` + `make_plugin.sh`(041 후보).
- 맥의 모델·ORT 자산을 이 PC `platforms/ambarella/assets/`로 복사(사용자) → 실제 `.enc` 생성.
- 보드에서 `--source compass` 수신 확인.
