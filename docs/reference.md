# gpcli 입력과 동작

`gpcli help`에서 명령 목록, `gpcli help COMMAND`에서 옵션을 확인합니다. 명령, 오류 코드와 JSON 키는 영문으로 고정합니다. 설명, 출시 노트와 파일명에는 한글을 사용할 수 있습니다.

## 명령줄에서 바로 수정하기

`plan`, `diff`, `validate`, `publish`는 동일한 입력 옵션을 사용합니다. 입력은 매니페스트와 직접 지정 방식 중 하나를 선택합니다. 직접 지정하면 현재 폴더의 `gpcli.json`을 읽지 않고, 빌드도 검색하지 않습니다. 상대 경로는 실행 폴더 기준입니다.

```sh
gpcli plan --package com.example.app --language ko-KR \
  --title '산책 노트' --short-description '산책하며 찍은 사진과 감상을 모아 보세요.'
gpcli plan --package com.example.app --assets store
gpcli plan --artifact app-release.aab --track internal --status draft
gpcli plan --package com.example.app --version-code 42 \
  --track production --status inProgress --user-fraction 0.05
```

| 목적 | 직접 입력 |
| --- | --- |
| 대상 앱 | `--package` 또는 `--artifact`에서 읽은 앱 ID. 두 값이 있으면 비교합니다. |
| 한 언어의 문구 | `--language`와 `--title`, `--short-description`, `--full-description`, `--video`, `--release-notes` 중 필요한 항목 |
| 한 언어의 이미지 | `--language`, `--type`, `--file`. 스크린샷은 `--file`을 표시할 순서대로 반복합니다. |
| 여러 언어 | `--brief`로 문구, `--assets`로 이미지 폴더를 지정합니다. 같은 종류의 직접 입력과 섞지 않습니다. |
| 연락처와 기본 언어 | `--contact-email`, `--default-language` |
| 빌드와 출시 상태 | `--artifact` 또는 `--version-code`를 선택합니다. `--track`, `--status`, `--user-fraction`, `--review`로 조정합니다. |

미리보기부터 실제 게시까지 같은 입력을 유지하세요. `--expect`는 로컬 계획, `--expect-diff`는 서버와 비교한 변경 목록까지 고정합니다. `publish --dry-run`은 로컬 작업이므로 `--expect-diff`, `--confirm`, `--allow-production`, `--allow-replace`와 함께 쓸 수 없습니다.

## 도움말을 프로그램에서 읽기

- `gpcli help --json`은 명령과 주제 목록을 제공합니다. `gpcli help publish --json`과 `gpcli publish --help --json`은 동일한 상세 결과를 반환합니다.
- `data.commands.publish`에서 `flags`, `requiredFlags`, `synopsis`, `effects`, `rules`, `examples`, `resultFields`, `states`, `seeAlso`를 확인합니다. `effects.network` 값은 `never`, `withOnline`, `always`, `unlessDryRun` 중 하나입니다. `opensEdit`, `mayUpload`, `mayCommit`, `writesOutsideEdit`는 실행 모드에 따라 발생할 수 있는 효과입니다.
- `data.options["--file"]`의 `repeatable`, `requires`, `conflictsWith` 등으로 인자를 조립합니다. 옵션 키는 `--`를 포함하고 배열 안의 이름에서는 접두사를 생략합니다. `requiredForWrite`는 실제 쓰기 요청에만 필요한 옵션을 나타냅니다.
- `examples[].argv`는 실행 파일 이름을 뺀 배열입니다. 실제 값으로 바꾼 후 인자 배열로 전달하세요. `remoteWrite`는 실제 파일이나 변경 내용을 Google로 전송할 수 있는 예제를 가리킵니다. 임시 편집 여부는 `effects.opensEdit`에서 확인합니다.
- `gpcli help --all --json`으로 전체 도움말을 받아 캐시할 때는 `data.version`을 확인하세요. 명령별 규칙은 `data.commandOptions`에 있습니다. `gpcli help errors --json`으로 실패 시 대응을 조회합니다. 사용법 오류에는 `error.details.helpArgv`가 포함됩니다.

## 매니페스트

기본 경로는 `gpcli.json`입니다. `-m FILE`로 파일을 지정하면 내부 경로는 매니페스트 위치 기준이고, `-m -`로 표준 입력을 읽으면 현재 폴더 기준입니다. 스키마는 `gpcli schema manifest --text` 또는 [매니페스트 스키마](../schemas/manifest.schema.json)에서 읽습니다. UTF-8 JSON을 사용합니다. 중복 키, 정의되지 않은 키와 비어 있는 업데이트는 거절합니다. 아래 예시는 필요한 파일이 있는 앱의 설정 형태를 보여 줍니다. 계정 없이 바로 실행 가능한 예제는 [스토어](../examples/store.json)와 [단계적 출시](../examples/rollout.json)를 참고하세요.

```json
{
  "schemaVersion": 1,
  "packageName": "com.example.walknotebook",
  "details": {
    "defaultLanguage": "ko-KR",
    "contactEmail": "support@example.com",
    "contactPhone": "+82 2 0000 0000",
    "contactWebsite": "https://example.com"
  },
  "listings": {
    "ko-KR": {
      "title": "산책 노트",
      "shortDescription": "걷다가 찍은 사진과 메모를 날짜별로 정리하세요.",
      "fullDescription": { "file": "store/ko-KR/full.txt" },
      "images": {
        "icon": { "file": "art/icon.png", "prepare": true },
        "featureGraphic": "art/feature.png",
        "phoneScreenshots": ["store/ko-KR/01.png", "store/ko-KR/02.png"]
      }
    }
  },
  "testing": {
    "walkers": {
      "createClosedTrack": true,
      "googleGroups": ["walkers@googlegroups.com"]
    }
  },
  "release": {
    "artifact": "app-release.aab",
    "track": "walkers",
    "status": "completed",
    "name": "1.2.0",
    "releaseNotes": {
      "ko-KR": { "file": "notes/ko-KR.txt" },
      "en-US": "Tap a date to open that day's notes."
    }
  },
  "review": "submit"
}
```

- 필수 값은 `schemaVersion: 1`, `packageName`, 그리고 `details`, `listings`, `testing`, `release` 중 하나 이상입니다. 매니페스트에서 생략한 스토어 정보와 언어는 보존합니다. 새 언어에는 제목·짧은 설명·전체 설명이 모두 필요합니다.
- `init`의 파일 옵션은 현재 폴더에서 찾고, 생성한 매니페스트 위치를 기준으로 경로를 기록합니다. `gpcli init --package com.example.app`에서 빌드를 찾지 못하고 다른 입력도 없으면 `app-release.aab`를 가리키는 양식을 만듭니다. `init -m -`는 파일 생성 없이 JSON 모드에서는 `data.manifest`로, `--text`에서는 매니페스트 자체로 출력합니다.
- `plan`은 로컬 입력을 모두 읽고 실제 전송될 문구, 전송할 이미지의 해시와 크기, 빌드의 버전과 권한을 반환합니다. 로컬 스키마 검사가 Google의 정책 적합성이나 게시 가능 여부까지 판단하지는 않습니다.
- `inspect --images --artifacts --testers walkers --countries production`으로 원격 상태를 확인합니다. `--images`는 언어마다 이미지 유형 8개를 조회합니다. 국가 설정은 이 명령에서 조회만 합니다.
- `gpcli inspect --package com.example.app --out store.json`은 현재 연락처, 기본 언어, 언어별 스토어 문구와 동영상 URL을 새 매니페스트 파일에 저장합니다. 이미지는 내려받지 않으며 출시나 테스터 설정도 내보내지 않습니다. `--out -`은 JSON 모드에서 `data.metadata.manifest`를 반환합니다. `--out - --text`는 매니페스트 자체를 출력합니다. 기존 파일을 지정하면 편집을 열기 전에 중단합니다. 필요한 필드만 남겨 수정한 뒤 `gpcli plan -m store.json`과 `gpcli diff -m store.json`으로 확인하세요. 오래된 파일의 전체 내용을 제출하면 이후 다른 사람이 수정한 문구를 되돌릴 수 있습니다.
- `review` 기본값은 `submit`입니다. `defer`는 거절 후 Console에서 직접 검토 요청해야 하는 경우에 사용하는 `changesNotSentForReview=true`입니다. Google이 이 옵션을 허용하지 않으면 오류를 반환합니다. 임의로 제출 방식이나 심사 중 변경을 바꾸지 않습니다. [커밋 동작](https://developers.google.com/android-publisher/api-ref/rest/v3/edits/commit)

## 준비된 Android 파일

`gpcli artifact --artifact app-release.aab`는 컴파일된 Android 매니페스트에서 패키지명, 버전 코드, 버전명, 대상 SDK, 디버그 여부와 권한을 읽습니다. 파일의 SHA-256을 계산하고 `signingMarker`에 서명 메타데이터가 있으면 `jar` 또는 `apkSigningBlock`을, 없으면 `null`을 반환합니다. APK도 지원합니다.

빌드와 서명은 앱 개발 환경에서 마칩니다. gpcli는 기존 파일만 읽으며 키스토어나 Android 개발 도구가 필요 없습니다. 일반 출시 트랙에는 서명 정보가 있는 릴리스 파일을 사용하세요. 디버그 가능 빌드와 패키지명이 다른 파일은 계획 단계에서 중단됩니다. 서명의 유효성과 키 소유권은 Google Play가 최종 확인합니다.

## 설명과 출시 노트

문자열로 직접 쓰거나 `{"file":"경로"}`로 지정합니다. 파일은 UTF-8로 읽고 끝의 공백과 줄바꿈을 제거합니다. 줄바꿈은 LF로 통일합니다. [스토어 제목과 설명](https://support.google.com/googleplay/android-developer/answer/9859152?hl=ko)은 각각 30자, 80자, 4,000자 이내입니다. 제목과 짧은 설명은 한 줄로 작성합니다. [출시 노트](https://support.google.com/googleplay/android-developer/answer/9859348?hl=ko)는 언어당 500자까지입니다. 언어는 Google Play가 지원하는 BCP 47 코드를 사용하세요. `video`에는 YouTube 동영상 URL을 넣습니다.

`gpcli compose --brief brief.json`은 사람이나 에이전트가 작성한 [언어별 사실과 문구](../examples/brief.json)를 아래 규칙으로 정리합니다. `--brief -`로 표준 입력을 받을 수 있습니다. 결과의 `data.listings`는 매니페스트 최상위에, `data.releaseNotes`는 `release` 안에 넣습니다. `init --brief`가 이 작업을 자동으로 합니다.

| 초안 키 | 쓰임 |
| --- | --- |
| `title`, `summary` | 제목과 짧은 설명 |
| `intro` | 전체 설명의 첫 문단. 생략하면 summary 사용 |
| `features` | 문장 또는 `{"name":"기능","benefit":"효용"}` 목록 |
| `closing`, `video` | 선택한 끝 문단과 동영상 링크 |
| `changes` | 이번 릴리스의 변경 사항 목록. 스토어 전용 변경에서는 생략 |

## 이미지

앱 개발 과정에서 공개 가능한 화면을 캡처해 두세요. 개인정보나 알림이 보이지 않는지 확인한 다음, 파일을 준비한 순서대로 직접 전달하거나 언어별 폴더로 묶어 올립니다. 기본 전송 경로는 원본 파일의 바이트를 유지합니다.

```sh
gpcli image --type phoneScreenshots --file 01.png
gpcli plan --package com.example.app --language ko-KR \
  --type phoneScreenshots --file 01.png --file 02.png
```

### 이미지 폴더와 규격

`init --assets store`는 언어 폴더 바로 아래에서 단일 이미지 파일과 스크린샷 하위 폴더를 찾습니다. 예를 들어 `store/ko-KR/featureGraphic.png`와 `store/ko-KR/phoneScreenshots/02.png`를 읽습니다. 스크린샷은 파일명의 숫자 순으로 정렬합니다. 직접 배열을 제공하면 배열 순서대로 게시합니다.

| 유형 | 규격 |
| --- | --- |
| `icon` | 512×512, 알파 포함 32비트 PNG, 최대 1MiB |
| `featureGraphic` | 1024×500, JPEG 또는 알파 없는 24비트 PNG |
| `tvBanner` | 1280×720, JPEG 또는 알파 없는 24비트 PNG |
| `phoneScreenshots`, `sevenInchScreenshots`, `tenInchScreenshots` | 각 변 320~3840px, 긴 변은 짧은 변의 2.3배 이하 |
| `wearScreenshots` | 정사각형, 한 변 384px 이상 |
| `tvScreenshots` | 각 변 320~3840px |

스크린샷은 기기 유형별 최대 8장, gpcli는 장당 최대 8MiB를 받습니다. 게시 요건에 맞게 최소 두 장의 실제 화면을 준비하세요. 새 언어에 모든 이미지가 필요한지는 앱과 기기 구성에 따라 확인합니다. [Play 스토어 이미지 지침](https://support.google.com/googleplay/android-developer/answer/9866151?hl=ko) · [API가 지원하는 유형](https://developers.google.com/android-publisher/api-ref/rest/v3/edits.images)

- 직접 변환을 원할 때만 `{"file":"art.png","prepare":true}` 또는 `init --prepare-images --assets store`를 사용합니다. 변환은 JPEG·PNG·WebP 정지 이미지에 대해 동작합니다. 아이콘과 배너는 중앙 기준으로 자르고 크기를 맞춥니다. 스크린샷은 비율을 유지해 필요한 경우에만 축소합니다. 아이콘을 제외한 투명 영역은 흰색으로 채웁니다.
- `gpcli image --type featureGraphic --file art.png --out preview.png`로 미리 확인합니다. 출력 파일을 생략하면 크기와 형식만 표시합니다. 큰 스크린샷은 PNG가 용량 한도를 넘을 때 JPEG로 변환합니다. `data.mime`과 맞는 확장자를 사용합니다.
- 출처를 알고 개발자가 확인했을 때만 각 이미지에 `aiGenerated: true` 또는 `false`를 지정합니다. 생략하면 생성 여부를 추정하거나 전송하지 않습니다.
- 지정한 언어와 유형의 목록 전체가 목표 상태입니다. 이미 같은 바이트와 순서이면 건너뛰고, 기존 목록 뒤에 추가만 하면 새 이미지만 올립니다. 순서 변경 또는 교체는 해당 유형만 임시 편집에서 지우고 다시 올립니다. `--allow-replace`가 필요합니다. 실수로 전부 삭제하지 않도록 빈 목록은 허용하지 않습니다.

## 출시 트랙과 테스터

내부 테스트용 빌드만 올리는 파일은 다음과 같습니다. `init`은 `internal`과 `draft`로 시작합니다. 아래의 `completed`는 해당 트랙의 대상 사용자에게 배포하려는 경우입니다.

```json
{
  "schemaVersion": 1,
  "packageName": "com.example.walknotebook",
  "release": {
    "track": "internal",
    "status": "completed",
    "artifact": "app-release.aab"
  }
}
```

[트랙](https://developers.google.com/android-publisher/tracks)은 `inspect`가 반환한 ID를 사용하세요. 내부 테스트는 요청한 `internal` 또는 `qa`를 우선합니다. 같은 기기 유형에 다른 이름만 있으면 `diff`의 `trackAliases`와 `track`에서 실제 대상을 확인하세요. 이때 게시하려면 검토한 `--expect-diff`를 주거나 실제 ID로 매니페스트를 고친 뒤 다시 비교합니다. 두 이름이 모두 있으면 별개로 처리합니다. 열려 있는 테스트의 `beta`, 비공개 트랙 ID, `production`, `wear:production` 등도 직접 지정합니다.

- `artifact`와 `versionCodes` 중 하나가 필요합니다. 새 파일이면 컴파일된 매니페스트의 `versionCode`를 읽고 Google 응답과 대조합니다. 파일 업로드와 함께 유지할 다른 코드가 있으면 `retainVersionCodes`에 넣습니다. 기존 버전을 승격할 때는 유지할 모든 코드를 `versionCodes`에 넣습니다.
- `name`은 Console의 출시 이름입니다. `inAppUpdatePriority`는 0~5입니다. 동일한 버전의 출시 상태를 바꿀 때 기존 이름과 지정하지 않은 언어의 출시 노트는 유지합니다.
- `draft`는 초안, `completed`는 해당 트랙 전체, `inProgress`는 단계적 출시입니다. `userFraction`은 0보다 크고 1보다 작은 비율입니다. `0.05`는 5%입니다. 프로덕션의 단계적 출시에만 `countryTargeting`으로 `{"countries":["KR","US"],"includeRestOfWorld":false}`처럼 대상을 제한할 수 있습니다. 전체 배포 국가 설정과 구분하세요.
- `halted`는 현재 트랙의 버전 코드 묶음을 지정합니다. 중단한 후에도 기존 사용자의 설치가 제거되지 않습니다. 완료된 출시를 중단하려면 Google의 대체 버전 요건을 충족해야 합니다. 재개 시 대상 지역과 비율을 다시 확인하고, 완료 시 `userFraction`과 `countryTargeting`을 제거합니다. [릴리스 필드와 제약](https://developers.google.com/android-publisher/api-ref/rest/v3/edits.tracks)
- `release.mapping`은 R8/ProGuard 매핑 파일, `release.nativeSymbols`는 네이티브 심벌 ZIP 경로입니다. 신규 빌드 전송 시에만 첨부합니다. 같은 빌드를 재사용하면 별도 첨부를 건너뛰고 경고합니다. 번들 자체에 포함한 심벌은 중복 지정할 필요가 없습니다. [디버그 파일 안내](https://support.google.com/googleplay/android-developer/answer/9848633?hl=ko)
- `testing.<track>.createClosedTrack`을 true로 설정하면 누락된 비공개 트랙을 생성합니다. 새 트랙은 일반 앱, Wear, Automotive에 지원됩니다. `testing.<track>.googleGroups`는 유지할 Google 그룹 전체입니다. 기존 그룹을 빼려면 `--allow-replace`가 필요합니다. [테스터 API](https://developers.google.com/android-publisher/api-ref/rest/v3/edits.testers)는 개인 이메일 목록을 관리하지 않습니다.

다음 예시에서 앞의 두 명령은 기존 코드 42의 5% 출시 계획을 로컬에서 생성하고 검사합니다. 마지막 `diff`만 Play에 접속합니다.

```sh
gpcli init -m production.json --package com.example.walknotebook \
  --track production --version-code 42 --status inProgress --user-fraction 0.05
gpcli plan -m production.json
gpcli diff -m production.json
```

`gpcli publish -m production.json --confirm com.example.walknotebook --allow-production`은 실제로 프로덕션 변경을 제출합니다. 승인된 앱과 범위에 한해 검토한 계획의 `--expect`와 `--expect-diff`를 함께 사용하세요.

## 별도 작업

다음 작업은 `edits.validate`나 `edits.delete`로 되돌릴 수 없습니다. 일반 게시와 분리합니다.

- [내부 앱 공유](https://developers.google.com/android-publisher/api-ref/rest/v3/internalappsharingartifacts/uploadbundle)는 `gpcli share --artifact demo.aab --dry-run`으로 확인합니다. `--dry-run` 대신 `--confirm com.example.app`을 주면 실제로 업로드하고 `data.downloadUrl`을 반환합니다. 테스트 트랙은 바뀌지 않습니다. 설치 링크는 비공개로 다루세요.
- [데이터 보안](https://developers.google.com/android-publisher/api-ref/rest/v3/applications/dataSafety)에는 소유자가 실제 동작을 확인한 [Play Console CSV](https://support.google.com/googleplay/android-developer/answer/10787469?hl=ko)를 사용합니다. `gpcli data-safety --package com.example.app --csv play-data-safety.csv --dry-run`으로 형식과 필수 응답을 확인합니다. 영문 헤더와 TRUE, FALSE, 빈칸 형식의 UTF-8 CSV를 받습니다. 응답의 진실성이나 모든 조건부 질문을 검증할 수는 없습니다. 기존 신고를 교체하려는 경우에만 `--dry-run`을 빼고 `--confirm com.example.app --expect 검토한_planId`를 넣습니다.
- `setup`은 [관리자 전용 접근 설정](setup.md)입니다.

## 응답과 오류

터미널 기본 출력은 텍스트이며 오류는 stderr에 표시됩니다. `--json`을 지정하거나 파이프로 연결하면 성공은 `{"ok":true,"schemaVersion":1,"command":"...","data":{...}}` 형태입니다. 실패는 `ok: false`와 `error.code`, `error.message`, `error.retryable`을 반환합니다. 진단에 따라 `error.hint`, `error.details`도 있습니다. stdout은 JSON 한 개이며, `--pretty`로 들여쓰기를 켤 수 있습니다.

| 종료 코드 | 의미 | 에이전트의 대응 |
| --- | --- | --- |
| 0 | 성공 | `data.state` 또는 명령별 결과를 확인합니다. |
| 1 | 예기치 않은 로컬 오류 | 버전과 설치 상태를 진단합니다. |
| 2 | 옵션, 매니페스트, 파일 문제 | 경로와 `details.issues`를 보고 수정합니다. |
| 3 | 인증 또는 권한 문제 | API 활성화, OAuth 범위, 앱별 권한을 확인합니다. |
| 4 | 승인 범위, 편집, 심사, 해시 충돌 | 다른 작업과 상태를 확인하고 변경 목록을 다시 검토합니다. |
| 5 | API 거절 또는 응답·정리 문제 | 요청 단계, Google 오류 사유와 Console 안내를 확인합니다. |
| 6 | 일시적 네트워크 또는 서버 문제 | 편집 상태와 앞서 완료한 작업을 확인하고 제한적으로 재시도합니다. |
| 7 | 최종 결과 미확정 | 자동 재시도를 중단하고 상태와 Console을 확인합니다. |
| 130 | 실행 중단 | 편집 정리 여부를 확인합니다. |

`error.details.editState`는 오류 처리 시점의 편집 상태입니다. `discarded`는 폐기, `open`은 정리 실패 가능성, `unknown`은 커밋 결과 미확정을 가리킵니다. 로컬 잠금이 남았다면 표시된 경로의 PID와 다른 배포 작업을 확인한 후 정리하세요. 강제 종료나 다른 컴퓨터의 동시 실행은 자동으로 조정할 수 없습니다.

빌드와 디버그 파일이 8MiB를 넘으면 전송 중에 [Google 재개 가능 업로드](https://developers.google.com/android-publisher/upload)를 사용합니다. 같은 프로세스에서 연결이 끊기면 서버가 받은 범위부터 재개합니다. 세션 URL은 출력하거나 디스크에 저장하지 않습니다. 프로세스를 재시작하면 새 업로드가 필요할 수 있습니다.

`data.state`가 `committed`여도 심사나 관리형 게시가 남을 수 있습니다. `gpcli status`에서 `data.releases[].activeArtifacts[].versionCode`가 대상 버전과 일치하는지 확인합니다. `gpcli status --package com.example.app --track internal --version-code 42`는 해당 코드가 포함된 출시만 반환합니다. `data.found`는 조회 성공 여부와 별개로 일치한 버전이 있는지 알려 줍니다. API는 [사용 중인 출시 목록](https://developers.google.com/android-publisher/api-ref/rest/v3/applications.tracks.releases/list)을 최대 20개 반환하므로 과거 모든 버전을 확인할 수는 없습니다. [Google의 출시 상태](https://developers.google.com/android-publisher/api-ref/rest/v3/applications.tracks.releases)는 `IN_REVIEW`, `NOT_APPROVED`, `APPROVED_NOT_PUBLISHED` 등을 구분합니다. 응답에는 `RELEASE_LIFECYCLE_STATE_` 접두사가 붙습니다. `PUBLISHED`는 부분 배포나 재개 가능한 중단 상태도 포함하므로 실제 비율과 트랙 상태는 `inspect`에서 확인합니다.
