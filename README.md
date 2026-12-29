# 선반 도우미 (cnc-helper)

화낙 CNC 선반용 프로그램을 도면 치수로 만들고 RS232C로 기계에 보내는 윈도우 프로그램입니다.
EXE 하나가 PC 화면과 휴대폰 화면을 함께 제공합니다.

> 실제 기계에서는 아직 시험하지 않았습니다. 첫 가공은 소재 없이, 싱글블록과 급이송 25% 이하로 확인하세요.

## 기능

- 쉽게 만들기: 모양 그림을 고르고 도면 치수만 넣기
- 외경 단·테이퍼·면취·R, 드릴, 보링, 홈, 바깥·안쪽 나사, 중심 탭, 절단
- 1차·2차 가공 연결
- 기계 6대로 보내기, 기계에서 가져오기
- 직접 쓴 코드 검사(소수점 빠짐 등)

설치와 기계 파라미터는 [web/guide.html](web/guide.html)에 있습니다.

## 구성

| 파일 | 내용 |
|---|---|
| `main.go` | 웹 서버, 저장, 설정, 로그인 |
| `gcode.go` | 코드 생성, 치수 검사, 코드 검사 |
| `thread.go` | 나사 깎는 순서(G92) |
| `holes.go` | C축 홀·탭 위치 계산과 확인(코드는 아직 만들지 않음) |
| `explain.go` | 코드를 읽어 가공 순서를 한글로 설명(화면용) |
| `op2.go` | 1차·2차 연결 |
| `link.go` | RS232C 송수신 (DC1/DC3) |
| `update.go` | 새 버전 확인, 업데이트, 되돌리기 |
| `sim.go` | 만든 코드를 따라가 보는 안전 확인(급이송, 척, 완성 치수). 걸리면 코드를 내주지 않음 |
| `web/` | 화면, 설치 설명서 |

## 시험과 빌드

Go가 필요합니다.

```bash
go test ./...
```

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=1.0.0" -o dist/cnc-helper.exe .
```

`VERSION`을 올리고 `NOTES.md`를 고쳐 `main`에 올리면 GitHub Actions가 시험한 뒤 자동으로 배포합니다. `VERSION`이 그대로면 배포하지 않습니다.
프로그램은 최신 Release를 확인해 업데이트 버튼을 보여 줍니다. `NOTES.md`는 사용자 화면에 그대로 나오므로 쉬운 말로 적습니다.

작업 자료는 EXE 옆 `CNC-DATA` 폴더에 저장되며 저장소에는 올리지 않습니다.
