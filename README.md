# gpcli

AI 에이전트가 개발자 본인의 Android 앱을 Google Play에 게시하는 CLI입니다. 한 파일에 빌드, 스토어 문구, 이미지, 연락처, 테스터와 출시 트랙을 적습니다. 에이전트가 변경 내용을 비교하고 Google 검증을 통과하면 한 번에 제출합니다.

- 터미널 질문 없이 JSON 파일이나 표준 입력을 받습니다. 성공과 실패 모두 표준 출력에 JSON 한 개를 씁니다.
- AAB·APK의 패키지명과 버전을 직접 읽고, 필요하면 [기존 업로드 키로 서명](docs/reference.md#빌드와-서명)합니다. 같은 빌드의 재업로드를 피하고 기존 버전의 승격, 점진 출시, 중지와 재개를 지원합니다.
- 앱의 실제 기능을 바탕으로 에이전트가 다국어 원고를 작성합니다. CLI는 문구와 출시 노트를 조립하고 길이를 검사합니다. 별도의 AI 서비스에 원고를 전송하지 않습니다.
- [테스트 기기에서 화면을 캡처](docs/reference.md#테스트-기기에서-캡처하기)하고 아이콘, 대표 이미지, TV 배너와 기기별 스크린샷의 크기·형식을 검사합니다. 선택하면 파일을 자동으로 변환합니다. 원본은 유지합니다.

**최초 등록에는 Play Console이 필요합니다.** 소유자가 앱을 만들고 약관에 동의하며 첫 빌드를 등록해야 합니다. 이후 기존 앱의 업데이트와 스토어 변경을 자동화합니다. [Google 편집 API의 범위](https://developers.google.com/android-publisher/edits)와 [필수 준비 사항](docs/setup.md)을 확인하세요.

## 1. 계정 없이 실행하기

Node.js 22.14 이상과 npm이 필요합니다. 소스 폴더에서 실행하세요.

```sh
npm ci
node dist/cli.js plan -m examples/store.json --pretty
node dist/cli.js compose --brief examples/brief.json --pretty
node dist/cli.js plan -m examples/rollout.json --pretty
```

위 명령은 Google Play에 접속하지 않습니다. 개발 중 다른 앱 폴더에서도 `gpcli`를 사용하려면 이 프로젝트에서 `npm link`를 실행합니다. 배포 파일은 `npm pack`으로 만들고 `npm install --global ./gpcli-0.1.0.tgz`로 설치할 수 있습니다. 자신의 개발 환경과 CI에서 사용하세요. [Google의 API 사용 지침](https://developers.google.com/android-publisher/api_usage)은 제3자 게시 대행과 개발자 자격 증명 공유를 제한합니다.

## 2. 에이전트에게 맡기기

[에이전트 스킬](skills/gpcli/SKILL.md)을 제공하거나 `gpcli guide`의 `data.markdown`을 읽게 하세요. 다른 도구에서도 `gpcli help publish`, `gpcli schema`, `gpcli schema brief`로 입력과 옵션을 확인할 수 있습니다.

> 이 앱의 릴리스 빌드와 최근 변경 사항을 확인해 줘. 실제 기능에 맞게 한국어와 영어 설명, 출시 노트를 작성하고 store 폴더의 이미지를 점검해 줘. gpcli로 내부 테스트용 초안을 준비하고 변경 계획을 보여 줘. 아직 Google에 전송하지 마.

에이전트는 앱 프로젝트에서 서명된 빌드와 [다국어 초안 예시](examples/brief.json)를 참고해 다음과 같이 설정을 만듭니다.

```sh
gpcli init --artifact app/build/outputs/bundle/release/app-release.aab \
  --brief brief.json --assets store --default-language ko-KR \
  --contact-email support@example.com --track internal --status draft
gpcli plan --pretty
```

`--artifact`를 생략하면 Gradle, React Native, Flutter의 일반적인 출력 폴더를 검색해 릴리스 AAB를 우선합니다. 후보가 여러 개면 직접 지정합니다. `--brief`와 `--assets`는 선택 사항입니다. `init`은 기존 `gpcli.json`을 덮어쓰지 않습니다. 문구나 이미지만 바꿀 때는 `--metadata-only --package com.example.app`을 사용하세요.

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

## 3. 검토 후 게시하기

[인증과 초기 설정](docs/setup.md)을 마치고, 아래 패키지명을 실제 앱으로 바꾸세요. 매니페스트를 받는 명령에서 `-m FILE`로 다른 파일을 선택할 수 있습니다. `-m -`는 표준 입력을 읽습니다. 파일 경로는 매니페스트 폴더 기준이며, 표준 입력일 때는 현재 작업 폴더 기준입니다.

| 명령 | Google Play에서 하는 일 |
| --- | --- |
| `gpcli plan` 또는 `gpcli publish --dry-run` | 네트워크 없이 파일과 입력을 검사하고 `planId`를 출력합니다. |
| `gpcli doctor --online -m gpcli.json` | 인증과 트랙 조회를 확인합니다. 쓰기 권한은 실제 편집에서 검증됩니다. |
| `gpcli inspect --images --artifacts` | 현재 정보를 읽고 임시 편집을 닫습니다. `--out store.json`을 추가하면 문구와 연락처를 새 설정 파일로 저장합니다. |
| `gpcli diff` | 서버 상태와 비교해 실제 변경 목록, `diffId`와 필요한 허용 옵션을 보여 줍니다. |
| `gpcli validate` | 실제 파일을 전송해 Google에서 검증하고 편집을 폐기합니다. |
| `gpcli publish --confirm com.example.app` | 차이를 다시 계산하고 변경 사항을 검증한 후 커밋합니다. 변경이 없으면 폐기합니다. |
| `gpcli status` | 새 편집을 열지 않고 트랙의 심사·배포 상태를 조회합니다. |

**주의할 점**

- `inspect`, `diff`, `validate`, `publish`는 임시 편집을 만듭니다. [Google의 편집 규칙](https://developers.google.com/android-publisher/edits)에 따라 다른 편집이 무효화될 수 있습니다. 앱별로 작업을 직렬화하고 실행 중 Console에서 수정하지 마세요.
- `draft`는 빌드를 배포하지 않습니다. **스토어 문구와 이미지는 테스트 트랙을 선택해도 앱 전체에 적용됩니다.** 테스트 전용 배포에는 매니페스트에서 `details`와 `listings`를 빼세요.
- 프로덕션 트랙에는 `--allow-production`이 필요합니다. 기존 이미지 교체, 그룹 제외, 대기 중인 출시 교체 등에는 `--allow-replace`가 필요합니다. 에이전트가 권한을 받은 범위에서만 사용하세요.
- `publish` 자체가 검증하므로 `validate`를 별도로 실행할 필요는 없습니다. `committed`는 편집 제출 성공을 뜻합니다. 실제 공개 여부는 `status --version-code 42`처럼 대상 버전을 지정하고 `releaseLifecycleState`로 확인하세요. [심사 중인 변경은 자동 취소하지 않습니다.](https://developers.google.com/android-publisher/api-ref/rest/v3/edits/commit)

### 검토한 변경만 제출하기

아래는 jq를 쓰는 예입니다. 에이전트는 JSON의 동일한 필드를 직접 읽어도 됩니다.

```sh
gpcli plan > plan.json
gpcli diff --expect "$(jq -er .data.planId plan.json)" > diff.json
jq -e '.data | {packageName, track, versionCodes, requires, changes}' diff.json
```

변경 범위를 확인한 뒤 승인된 대상에만 실행합니다. `--expect`는 로컬 파일과 설정을, `--expect-diff`는 실제 변경 목록까지 고정합니다.

```sh
gpcli publish --confirm com.example.app \
  --expect "$(jq -er .data.planId plan.json)" \
  --expect-diff "$(jq -er .data.diffId diff.json)"
gpcli status --package com.example.app --track internal
```

## 더 알아보기

- [인증, API 활성화, 서비스 계정과 앱 권한](docs/setup.md)
- [전체 매니페스트, 이미지 규격, 출시 승격, 데이터 보안과 오류 처리](docs/reference.md)
- [에이전트 스킬](skills/gpcli/SKILL.md) · [스토어 전용 예제](examples/store.json) · [5% 단계적 출시 예제](examples/rollout.json)

## 개발과 검증

```sh
npm run check
npm test
npm run test:e2e
```

테스트는 임시 키와 직접 빌드한 테스트 앱, 로컬 모의 서버를 사용합니다. Play 자격 증명은 필요 없습니다. 공식 API의 경로, 본문, 쿼리와 미디어 형식을 추가로 대조하려면 [Discovery 문서](https://androidpublisher.googleapis.com/$discovery/rest?version=v3)를 파일로 받아 다음처럼 실행합니다.

```sh
GPCLI_TEST_DISCOVERY=/path/to/androidpublisher-v3.json npm run test:all
```

JDK 21과 Android SDK Build Tools 35.0.1을 설치한 환경에서는 `JAVA_HOME`과 `GPCLI_BUILD_TOOLS`를 각 설치 디렉터리로 지정하고 `GPCLI_TEST_SIGNING=1 npm test`로 로컬 서명까지 검증할 수 있습니다. 테스트가 일회용 키를 만들고 삭제합니다.
