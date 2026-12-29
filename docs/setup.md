# 인증과 초기 설정

`gpcli help auth`로 인증 방식을 확인하고 `gpcli doctor --pretty`로 계정 없이 준비 목록과 공식 문서 링크를 읽습니다. 준비 목록의 각 항목은 앱 소유자가 확인합니다. 실제 확인 범위는 `data.auth.verified`로 구분합니다.

## 처음 한 번 필요한 소유자 작업

1. [Play Console](https://play.google.com/console/)에서 개발자 계정 확인을 완료하고 앱을 만듭니다. 패키지명, 기본 언어, 앱·게임 구분, 유료·무료를 결정하고 필요한 약관과 수출 관련 선언을 확인합니다. [앱 생성 안내](https://support.google.com/googleplay/android-developer/answer/9859152?hl=ko)
2. 앱 서명 설정을 확인하고 첫 서명 빌드를 Console에 등록합니다. 신규 앱의 일반적인 배포 형식은 AAB입니다. 편집 API는 이미 존재하고 첫 업로드가 끝난 앱을 대상으로 합니다. [Google 편집 API](https://developers.google.com/android-publisher/edits) · [앱 서명](https://developer.android.com/studio/publish/app-signing)
3. [앱 콘텐츠](https://support.google.com/googleplay/android-developer/answer/9859455?hl=ko)에서 개인정보처리방침, 광고, 심사용 접근 방법, 콘텐츠 등급, 타깃 연령과 민감한 권한 등을 실제 앱과 SDK 동작에 맞게 확인합니다. 데이터 보안 선언은 검토한 CSV가 있으면 `gpcli data-safety`로 제출할 수 있습니다. 권한 목록만 보고 수집 여부를 추정하지 마세요.
4. 카테고리, 태그, 가격, 배포 국가, 관리형 게시와 첫 공개에 필요한 Console 작업을 확인합니다. 일부 설정은 업데이트 시에도 Console에서 관리합니다. [출시 준비와 배포](https://support.google.com/googleplay/android-developer/answer/9859348?hl=ko)
5. 2023년 11월 13일 이후 생성한 개인 개발자 계정에 적용되는 [비공개 테스트 요건](https://support.google.com/googleplay/android-developer/answer/14151465?hl=ko)을 확인합니다. 해당 계정은 프로덕션 액세스를 신청하기 전에 최소 12명이 연속 14일간 참여한 비공개 테스트가 필요합니다. 그룹에 사용자를 추가하는 것만으로 실제 참여 요건을 충족하지 않습니다.

## 게시용 서비스 계정

[Google Play Developer API 시작 안내](https://developers.google.com/android-publisher/getting_started)에 따라 기존 Google Cloud 프로젝트에서 Google Play Android Developer API를 활성화하고, 앱별 게시 계정에 필요한 Play Console 권한을 줍니다. 이미 설정되어 있다면 아래 `setup` 과정은 생략합니다.

[Google API 사용 지침](https://developers.google.com/android-publisher/api_usage)을 확인하고 개발자 본인의 앱을 신뢰할 수 있는 환경에서 관리하세요.

**인증 우선순위**

1. 실행 환경에 `GPCLI_ACCESS_TOKEN`이 있으면 Bearer 접두사를 제외한 단기 OAuth 액세스 토큰으로 사용합니다. 직접 제공한 토큰은 만료되면 교체해야 합니다.
2. 그 외에는 Google 공식 인증 라이브러리가 [Application Default Credentials](https://docs.cloud.google.com/docs/authentication/application-default-credentials)를 찾습니다. `GOOGLE_APPLICATION_CREDENTIALS`에는 신뢰하는 인증 설정 파일의 절대 경로를 지정할 수 있습니다. CI에서는 [Workload Identity Federation](https://docs.cloud.google.com/iam/docs/workload-identity-federation)과 게시용 서비스 계정 위임을 권장합니다.

Play API에는 `https://www.googleapis.com/auth/androidpublisher` 범위가 필요합니다. 사용자 ADC와 기존 액세스 토큰에도 이 범위가 포함되어야 합니다. Cloud IAM의 역할과 Play Console의 앱 권한은 별개입니다.

```sh
export GOOGLE_APPLICATION_CREDENTIALS=/secure/credentials/publisher.json
gpcli doctor --online --package com.example.app --track internal
gpcli status --package com.example.app --track internal
```

패키지명을 생략하고 매니페스트도 주지 않은 `doctor --online`은 인증 헤더를 준비할 수 있는지만 확인합니다. 패키지를 주면 해당 트랙의 출시 목록에 읽기 요청을 보냅니다. 조회가 성공해도 게시 권한을 보증하지 않습니다.

키·토큰과 키스토어를 앱 저장소, 에이전트 프롬프트, CLI 인수, `gpcli.json`에 넣지 마세요. 신뢰할 수 있는 작업 환경에서 검토한 매니페스트만 사용하세요. 상대 경로와 절대 경로 모두 로컬 파일을 참조할 수 있습니다. 계획과 변경 내역에는 공개 전 문구, 연락처, 그룹 주소가 포함될 수 있습니다.

## 선택 사항으로 관리자가 설정 자동화하기

`setup`은 별도의 관리자 작업입니다. 이미 권한을 가진 관리자의 인증이 필요합니다. 앱 소유자의 권한 동의 없이 새 권한을 얻지 않습니다. 일상 배포에는 이 관리자 인증을 사용하지 마세요.

관리자 본인의 Play Console 개발자 ID와 전용 서비스 계정 주소를 사용합니다. 아래의 숫자와 주소는 예시입니다. 앱이 Play Console에서 패키지명으로 식별되는 상태여야 합니다. 숫자 앱 ID만 있는 초기 초안은 Console에서 설정하세요.

```sh
gpcli setup -m gpcli.json --developer-id 1234567890123456789 \
  --service-account gpcli-agent@my-project.iam.gserviceaccount.com \
  --dry-run --pretty
```

1. `data.packageName`, `developerId`, `email`, `permissions`를 확인합니다. `--dry-run`은 필요한 권한을 계산합니다. 계정의 기존 권한은 실제 실행 때 확인합니다.
2. 기존 프로젝트의 API 활성화와 서비스 계정 생성도 맡기려면 미리보기와 실행 양쪽 모두에 `--provision-cloud`를 넣습니다. 서비스 계정 이메일에서 프로젝트 ID를 읽습니다. [프로젝트 조회](https://docs.cloud.google.com/resource-manager/reference/rest/v1/projects/get) 후 [Service Usage](https://docs.cloud.google.com/service-usage/docs/reference/rest/v1/services/enable)로 Android Publisher와 IAM API를 활성화하고 [서비스 계정](https://docs.cloud.google.com/iam/docs/reference/rest/v1/projects.serviceAccounts/create)을 조회하거나 생성합니다. 자체적으로 키를 만들거나 Cloud IAM 역할을 부여하지 않습니다.
3. Cloud 작업에만 `GPCLI_CLOUD_ACCESS_TOKEN` 또는 ADC의 `https://www.googleapis.com/auth/cloud-platform` 범위를 사용합니다. 실행자에게 프로젝트 조회, API 상태 조회·활성화, 서비스 계정 조회·생성 권한과 Service Usage 사용 환경이 필요합니다. Play 측 관리자는 대상 앱의 사용자·권한을 관리할 수 있어야 합니다.
4. 명시적으로 허가한 설정에 한해 같은 옵션으로 `--dry-run`을 빼고 `--confirm com.example.app --expect 검토한_planId`를 추가합니다. 프로덕션 권한에는 `--allow-production`도 추가합니다. 계획에는 앱 패키지, 계정, 개발자 ID, 권한과 Cloud 작업이 포함됩니다.

| 작업 | 요청하는 앱 단위 권한 |
|---|---|
| 기본 조회 | `CAN_VIEW_NON_FINANCIAL_DATA` |
| `listings` 또는 `details` | `CAN_MANAGE_PUBLIC_LISTING` |
| `testing` | `CAN_MANAGE_TRACK_USERS` |
| 테스트 트랙 출시 | `CAN_MANAGE_TRACK_APKS` |
| 프로덕션 출시 | `CAN_MANAGE_PUBLIC_APKS` |
| 별도로 `--grant-content` 선택 | `CAN_MANAGE_APP_CONTENT` |

`setup`은 [사용자 목록](https://developers.google.com/android-publisher/api-ref/rest/v3/users/list)을 확인하고 대상 서비스 계정이 없으면 [초대](https://developers.google.com/android-publisher/api-ref/rest/v3/users/create)합니다. [앱별 권한](https://developers.google.com/android-publisher/api-ref/rest/v3/grants)에 필요한 항목만 추가합니다. 기존 권한을 자동으로 회수하지 않습니다. 일부 권한만 보이거나 만료된 계정이면 중단합니다. 같은 계정을 다른 관리자가 동시에 수정하지 않도록 하세요.

이 작업은 앱 편집 트랜잭션 밖에서 순차 실행됩니다. 중간에 실패하면 이미 완료된 작업이 유지됩니다. `error.details.completedSteps`와 Console을 확인합니다. `accessState`가 `INVITED`이면 초대 수락이나 반영을 확인합니다. 실행 환경이 새 계정으로 인증하도록 별도 구성한 뒤 `gpcli doctor --online -m gpcli.json`으로 확인하세요.
