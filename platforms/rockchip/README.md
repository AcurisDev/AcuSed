# AcuSed — Rockchip (SEIREN 메인 보드)

- 상태: draft (자리만 — 아직 구현 없음)
- 갱신: 2026-11-27
- 범위: platforms/rockchip (GD-094 D)

SEIREN 메인 프로젝트(Go, Rockchip RK3568J · Radxa CM3J)는 이 저장소를 **라이브러리로 import**한다 —
`github.com/milesgo/acused`의 `acused.Run`(루트 [acused.go](../../acused.go)). 종합 판단은 SEIREN이 하고 AcuSed는
소리 인식 이벤트를 낸다. 그래서 이 폴더에 들어갈 것은 단독 실행·시험용 main과 설정이다.

예정:

- **입력**: XMOS XVF3800을 I2S로 연결해 ALSA 장치로 받는다(설계 브리프: 16 kHz 2ch — 처리 채널 + 원음 채널) →
  `source.Device`(-tags live) + 채널 선택 설정.
- **백엔드**: 공통 ONNX(CPU)로 시작, RKNN(NPU)은 나중에 이 폴더의 자산(assets/)으로 붙인다(GD-095).
- **빌드**: Ubuntu에서 Rockchip SDK 툴체인(`CC`)으로(GD-096). 자산은 `assets/`(git 제외) + `ASSETS.md`.
- **서비스**: systemd 유닛(자동 시작·재시작).

SEIREN에서 import할 때(비공개 저장소): `GOPRIVATE=github.com/milesgo/*` 그리고
`git config --global url."git@github.com-milesgo:Milesgo/".insteadOf "https://github.com/milesgo/"`.
같은 워크스페이스에서는 `go.work`로 바로 쓴다.
