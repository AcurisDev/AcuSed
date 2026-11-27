# AcuSed — Rockchip (SEIREN 메인 보드)

- 상태: draft (자리만 — 아직 구현 없음)
- 갱신: 2026-11-27
- 범위: platforms/rockchip (GD-094 D)

SEIREN 메인 프로젝트(Go, Rockchip RK3568J · Radxa CM3J)는 이 저장소를 **라이브러리로 import**한다 —
`github.com/acurisdev/acused`의 `acused.Run`(루트 [acused.go](../../acused.go)). 종합 판단은 SEIREN이 하고 AcuSed는
소리 인식 이벤트를 낸다. 그래서 이 폴더에 들어갈 것은 단독 실행·시험용 main과 설정이다.

보드(루트 SD-011): 개발은 **Radxa CM3I(RK3568)**, 양산은 **CM3J(RK3568J)** — SoC 계열이 같아 소프트웨어 · NPU 결과를 옮겨 쓴다.
사용자가 CM3I에서 NPU FP16 동작을 확인했다(INT8보다 다소 느림 — 수치는 이 저장소에 기록 없음, 미검증).

예정:

- **입력**: XMOS XVF3800을 I2S로 연결해 ALSA 장치로 받는다(설계 브리프: 16 kHz 2ch — 처리 채널 + 원음 채널) →
  `source.Device`(-tags live) + 채널 선택 설정. XVF3800의 부팅 · 제어는 SPI(go-xvf3800 몫, 이 엔진은 오디오만 받는다).
- **임계값 재보정**: 지금 판정 규칙은 맥 USB · Ambarella DMIC 입력으로 맞춘 것이다. XVF 처리 출력(빔포밍 · 잡음 억제 후)은
  레벨 · 스펙트럼이 달라서 레벨 게이트 · 정규화 · 카테고리 임계값을 실측으로 다시 맞춰야 한다(미착수).
- **백엔드**: 공통 ONNX(CPU)로 시작, RKNN(NPU)은 나중에 이 폴더의 자산(assets/)으로 붙인다(GD-095).
- **빌드**: Ubuntu에서 Rockchip SDK 툴체인(`CC`)으로(GD-096). 자산은 `assets/`(git 제외) + `ASSETS.md`.
- **서비스**: systemd 유닛(자동 시작·재시작).

SEIREN에서 import할 때(비공개 저장소): `GOPRIVATE=github.com/acurisdev/*` 그리고
`git config --global url."git@github.com-acurisdev:AcurisDev/".insteadOf "https://github.com/acurisdev/"`.
같은 워크스페이스에서는 `go.work`로 바로 쓴다.
