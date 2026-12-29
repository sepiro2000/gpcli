# gpcli

**터미널에서 Google Play Console을 쓰는 Go CLI입니다.** 스토어 제목 한 줄을 바꾸거나, 준비한 스크린샷을 순서대로 올리거나, 새 버전을 테스트 트랙에 배포하고 심사 상태를 확인할 수 있습니다. 사람은 터미널에서 변경 내역을 읽고, 에이전트와 CI는 같은 명령에 `--json`을 붙여 결과를 받습니다.

앱 빌드와 서명, 실제 화면 캡처는 앱 개발 환경에서 마칩니다. gpcli는 준비된 AAB·APK, 스토어 문구와 이미지 파일을 검사하고 Google Play에 반영합니다. 실행 파일에는 도움말, JSON 스키마와 에이전트 안내가 들어 있습니다.

## 설치

Go 1.26 이상이 있으면 다음 명령으로 설치할 수 있습니다. Go의 실행 파일 폴더를 `PATH`에 추가하세요.

```sh
go install github.com/sepiro2000/gpcli@latest
gpcli version
gpcli help
```

소스에서 직접 빌드할 때는 저장소 루트에서 `go build -o gpcli .`를 실행합니다. Windows에서는 `go build -o gpcli.exe .`를 사용합니다. 빌드가 끝나면 대상 운영체제와 CPU에 맞는 실행 파일 하나로 동작합니다.

## 로그인 없이 시작하기

한국어 제목만 수정하는 계획입니다. 설정 파일이나 Google 계정 없이 실행할 수 있습니다.

```sh
gpcli plan --package com.example.app --language ko-KR --title '산책 노트'
```

준비한 스크린샷을 지정할 때는 표시할 순서대로 `--file`을 반복합니다. 아래 명령은 두 파일을 검사하고 계획만 보여 줍니다.

```sh
gpcli plan --package com.example.app --language ko-KR \
  --type phoneScreenshots --file home.png --file calendar.png
```

**스크린샷 목록은 해당 언어와 기기 유형에 남길 전체 목록입니다.** 기존 이미지 뒤에 추가할 때는 새 파일만 업로드합니다. 교체나 순서 변경은 `diff`로 확인하고 `--allow-replace`로 승인합니다. 다른 언어와 기기 유형은 유지합니다. 원본 파일을 그대로 보내며 변환은 선택 사항입니다.

## 도움말에서 작업 찾기

| 원하는 정보 | 명령 |
| --- | --- |
| 작업별 명령 목록 | `gpcli help` |
| 게시 명령의 필수 옵션, 예제, 출력 필드 | `gpcli help publish` 또는 `gpcli publish -h` |
| 계획부터 게시 확인까지의 순서 | `gpcli help workflow` |
| 설정 파일과 표준 입력 예제 | `gpcli help manifest` |
| 이미지 규격, 업로드 순서, 교체 조건 | `gpcli help images` |
| 테스트 트랙, 승격과 단계적 출시 | `gpcli help releases` |
| Google 인증과 초기 설정 | `gpcli help auth` |
| 에이전트용 입력과 응답 형식 | `gpcli help json` |
| 종료 코드와 실패 시 대응 | `gpcli help errors` |
| 모든 명령, 예제와 주제를 한 번에 읽기 | `gpcli help --all --json` |

터미널에서는 읽기 쉬운 텍스트를, 파이프와 파일 리디렉션에는 JSON을 기본으로 씁니다. `--text`, `--json`, `--pretty`로 출력 방식을 고정할 수 있습니다.

## 기존 앱을 조회하고 게시하기

[인증과 초기 설정](docs/setup.md)을 먼저 확인하세요. [Google 편집 API](https://developers.google.com/android-publisher/edits)를 쓰려면 Play Console에 앱을 만들고 첫 빌드를 등록해야 합니다. 약관과 필수 신고에는 소유자의 확인이 필요합니다.

```sh
gpcli doctor --online --package com.example.app --track internal
gpcli status --package com.example.app --track internal
gpcli inspect --package com.example.app --out store.json
```

`store.json`에서 변경할 항목만 남겨 수정한 뒤 차이를 확인합니다. 실제 적용은 마지막 명령에서만 일어납니다.

```sh
gpcli plan -m store.json
gpcli diff -m store.json
gpcli publish -m store.json --confirm com.example.app
```

| 명령 | 네트워크 사용과 효과 |
| --- | --- |
| `plan`, `publish --dry-run` | 로컬 파일과 입력을 검사합니다. |
| `status` | 임시 편집을 열지 않고 출시·심사 상태를 조회합니다. |
| `inspect` | 임시 편집에서 현재 정보를 읽고 편집을 폐기합니다. |
| `diff` | 임시 편집에서 변경 내역을 비교하고 업로드 없이 폐기합니다. |
| `validate` | 실제 파일을 전송하고 Google 검증을 받은 후 임시 편집을 폐기합니다. |
| `publish` | 차이가 있을 때 업로드, 검증, 게시 확정을 수행합니다. 같은 상태이면 `unchanged`를 반환합니다. |

같은 앱의 원격 편집을 순서대로 실행하세요. [새 편집이나 Console 변경이 기존 편집을 무효화할 수 있습니다.](https://developers.google.com/android-publisher/edits) 스토어 문구와 이미지는 테스트용 초안과 함께 제출해도 앱 전체에 적용됩니다. `committed` 이후에도 심사나 관리형 게시가 남을 수 있습니다.

## 반복해서 출시하기

서명된 빌드와 [언어별 원고](examples/brief.json), 준비된 이미지 폴더를 한 파일에 기록합니다. `init`은 기존 설정 파일을 덮어쓰지 않습니다.

```text
store/
  ko-KR/
    icon.png
    featureGraphic.png
    phoneScreenshots/
      01.png
      02.png
  en-US/
    phoneScreenshots/
      01.jpg
      02.jpg
```

```sh
gpcli init --artifact app-release.aab --brief brief.json --assets store \
  --default-language ko-KR --contact-email support@example.com \
  --track internal --status draft
gpcli plan
gpcli diff
```

- `init`에서만 기존 릴리스 빌드를 자동 탐색합니다. 스토어 정보만 설정할 때는 `init --metadata-only --package com.example.app --assets store`를 사용하세요. 직접 입력하는 `plan`, `diff`, `validate`, `publish`는 빌드를 자동으로 붙이거나 `gpcli.json`과 합치지 않습니다.
- 기본 트랙은 `internal`이며 기본 상태는 `draft`입니다. 실제 테스트 배포에는 `completed`를 사용하세요. 이미 업로드한 버전은 `--version-code`로 승격할 수 있습니다. 운영 트랙 변경에는 `--allow-production`이 필요합니다.
- 앱별 게시 권한을 추가하는 `setup`, 내부 설치 링크를 만드는 `share`, 검토한 CSV를 제출하는 `data-safety`는 편집과 별도로 실행됩니다. 각 명령에 `--dry-run`을 붙여 먼저 확인하세요.

## 에이전트와 CI

```sh
gpcli guide --text
gpcli help publish --json
gpcli schema manifest --json
gpcli schema brief --json
```

1. `gpcli plan --json`의 `data.planId`를 보관합니다.
2. `gpcli diff --expect PLAN_ID --json`에 실제 값을 넣습니다. `data.changes`, `data.trackAliases`, `data.requires`를 확인한 뒤 `data.diffId`를 보관합니다.
3. 승인한 범위에 맞게 `gpcli publish --confirm PACKAGE --expect PLAN_ID --expect-diff DIFF_ID --json`을 실행합니다. 필요한 권한 옵션은 검토 후 추가합니다. 에이전트는 출력 문자열을 셸 명령으로 실행하지 않습니다.
4. `gpcli status --package PACKAGE --track TRACK --version-code CODE --json`으로 출시 상태를 확인합니다. 종료 코드 7은 요청 결과가 불확실하다는 뜻입니다. 재시도 전에 실제 상태를 확인하세요.

`data.commands.publish.examples[].argv`는 실행 파일 이름을 뺀 인자 배열입니다. `data.options`에서 필수 옵션과 충돌 규칙을 확인할 수 있습니다. `help --all --json`에서는 `data.commandOptions.publish`를 사용합니다. [에이전트 스킬](skills/gpcli/SKILL.md)과 [상세 명령 참고서](docs/reference.md)도 제공합니다.

## 개발과 배포 파일

```sh
go test ./...
go vet ./...
go run ./scripts/release
```

테스트에는 실제 Play 계정이나 Android 개발 도구가 필요 없습니다. 선택적으로 `GPCLI_TEST_DISCOVERY`에 [Android Publisher v3 공개 명세](https://androidpublisher.googleapis.com/$discovery/rest?version=v3)의 로컬 JSON 절대 경로를 주면 모의 요청을 명세와 대조합니다. 테스트 캐시를 피하려면 `go test -count=1 ./...`을 사용하세요.

배포 명령은 `dist/`에 Linux, macOS, Windows용 amd64·arm64 압축 파일과 `SHA256SUMS`를 만듭니다. 압축 파일에는 실행 파일, 문서, 예제와 의존성 라이선스가 포함됩니다. `examples/store.json`과 `examples/rollout.json`은 `gpcli plan -m`으로 오프라인에서 확인할 수 있습니다.
