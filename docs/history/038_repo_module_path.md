# 038 — 저장소·모듈 경로 변경: AcurisDev/AcuSed

> 실행: 2026-11-27. 프롬프트 파일 없이 대화에서 진행. [GD-098](../decisions.md)(GD-094 (A)의 저장소·모듈 경로 부분 대체).
> 앞 작업: [history/037](037_rename_followup.md). 코드 동작 변경 없음(import 경로만). 하드웨어 사용 없음.

## 배경

- 036에서 원격을 `Milesgo/AcuSed`로 올렸는데 잘못 올린 것이었다(사용자). 앞으로 계속 쓸 주소는 **`git@github.com:AcurisDev/AcuSed.git`**.
- 사용자 SSH 설정에 별칭 `github.com-acurisdev`(키 `~/.ssh/git_acuris`)가 있다. `ssh -T git@github.com-acurisdev` → `Hi AcurisDev!` 인증 확인, `git ls-remote` → 새 저장소는 비어 있음.
- 사용자 결정: 원격과 함께 **Go 모듈 경로도 바꾼다**. 근거 — 모듈 경로가 원격과 어긋나면 SEIREN이 워크스페이스 밖에서 `go get`할 때 경로 불일치가 난다. SEIREN 저장소가 아직 없어 바깥 import가 없으므로 지금이 비용 최소.

## 한 일

1. `git remote set-url origin git@github.com-acurisdev:AcurisDev/AcuSed.git`(fetch·push 둘 다).
2. 모듈 경로 `github.com/milesgo/acused` → **`github.com/acurisdev/acused`**(Go 관례 소문자, GitHub는 대소문자 무시) — `go.mod` + Go 파일 66개의 import 경로 일괄 치환. `gofmt -l` 깨끗(import 순서 변화 없음).
3. 문서: `CLAUDE.md`(저장소·별칭·모듈), `README.md`(저장소·import 예시·`GOPRIVATE`), `platforms/ambarella/README.md`(clone 주소), `platforms/rockchip/README.md`(모듈·`GOPRIVATE`·`insteadOf`), `docs/handoff.md`.
4. `docs/decisions.md`: **GD-098** 추가, GD-094에 "(A)의 저장소·모듈 경로는 GD-098로 Superseded" 표시(본문은 고쳐 쓰지 않음). 요약표에 빠져 있던 **GD-093~097 행 보충** + GD-098 행.

## 고치지 않은 것 (의도)

- 과거 기록(`docs/history/036`, `impl_history.md`의 036 항목, GD-094 본문, `HandOff_2026-07-23.md`의 커밋 author 메모) — 당시 사실이라 그대로.
- 사용자 `~/.ssh/config`의 `User arcurisdev` — GitHub SSH 사용자는 `git`이어야 하지만, 원격 주소에 `git@`이 있으면 그게 우선해서 동작한다(`milesgo` 항목도 같은 형태). 사용자 파일이라 건드리지 않음.
- GitHub의 옛 `Milesgo/AcuSed` 저장소 — 지울지 둘지는 사용자 몫(되돌릴 수 없는 작업).

## 검증

```
go build ./... && go vet ./... && go test -count=1 ./...                         → 21 패키지 ok
CGO_ENABLED=1 ORT_DYLIB_PATH=…/libonnxruntime.dylib(1.22.2)
  go vet -tags 'onnx live zmq' ./... && go test -count=1 -tags 'onnx live zmq' ./... → 21 패키지 ok
platforms/mac/build.sh → dist/acused 정상
grep milesgo (Go 파일·go.mod) → 없음
```

## 교차 영향 (루트 총괄 — 계약 변경 요청으로 보고)

루트 문서가 옛 주소를 담고 있다: 루트 `CLAUDE.md` §3 표(`Milesgo/AcuSed`)·§6(원격·`GOPRIVATE=github.com/milesgo/*`·`insteadOf`), `Docs/decisions.md` SD-012(모듈 경로·원격), `.claude/agents/acused.md`(모듈·원격). `go.work`는 디렉터리(`./AcuSed`)만 가리켜 영향 없음.

## 다음 할 일

- 새 원격으로 첫 push(사용자 확인 후): `git push -u origin master`.
- 루트 총괄: 위 루트 문서 갱신.
- 기존 후보(037 참고): CPRO 회신 대응, CCTV 보드 새 묶음 확인, and_gate 연결, Rockchip.
