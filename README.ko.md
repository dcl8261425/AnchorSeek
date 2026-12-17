# AnchorSeek · 채팅창을 버린 무광고 구조화 인텐트 클러스터 검색 엔진

**[English](README.md)** | **[简体中文](README.zh-CN.md)** | **[日本語](README.ja.md)** | **한국어**

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Release](https://img.shields.io/badge/Release-v1.1.4-4F46E5.svg)](Makefile)
[![Core](https://img.shields.io/badge/Core-Pure_Go_1.23_(Zero_CGO)-00ADD8.svg)](go.mod)
[![Android](https://img.shields.io/badge/Android-Native_Kotlin_%2B_Jetpack_Compose-3DDC84.svg)](android/)
[![Protocol](https://img.shields.io/badge/Protocol-AnchorSeekProtocol%2F1.0_%2B_AnchorHub%2F1.0-059669.svg)](docs/PROTOCOL_SPEC.md)

**AnchorSeek**는 **Windows / macOS / Linux(단일 실행 파일 · 무설치 · 약 13MB)** 및 **네이티브 Android(Kotlin + Jetpack Compose)** 환경에서 동작하는 안티 채팅(Anti-Chat), 무광고, 로컬 우선(Local-First) 구조화 검색 및 플레이북 아카이브 엔진입니다. 여러 공식 웹 검색 LLM의 1차 출처를 병렬 교차 검증하여 로컬 SQLite의 2단계 **인텐트 클러스터(Intent Cluster)** 트리로 정리하며, `< 2ms` 만에 대화형 챕터 트리로 복원되는 **듀얼 소울 PDF(Dual-Soul PDF)** 내보내기와 **GitHub 정적 인텐트 허브(`AnchorHub/1.0`)** 구독 및 무손실 증분 동기화를 지원합니다.

## 왜 또 다른 채팅 UI를 만들지 않았나요?

대부분의 오픈소스 AI 클라이언트는 선형적인 채팅창(Chat UI)을 복제합니다. 하지만 기술 문서를 조사하거나, SaaS 및 플랫폼 수수료를 비교하고, 기업 실적 발표를 대조하거나, 단계별 트러블슈팅을 진행할 때 채팅 로그는 매우 비효율적입니다. 15번째 추가 질문을 할 때쯤이면 2번째 질문의 핵심 전제 조건이 묻혀버리고, 기존 검색 엔진 첫 페이지는 제휴 마케팅용 SEO 홍보성 글로 도배되어 있으며, 정리된 결과를 동료에게 공유하려면 끝없이 긴 채팅 스크린샷을 찍어야 합니다.

AnchorSeek는 제품의 경계를 명확히 그었습니다:

- **하지 않는 일**:
  - 일상 잡담, 수학/물리 공식 유도, 대규모 코드 생성 —— 이러한 순수 추론이나 코딩 작업은 범용 대화형 AI나 코드 IDE에 맡기세요.
  - 검색창에 `안녕`, `hi`를 입력하거나 빈칸으로 Enter를 누르면 **토큰 소모 없이(`0 Token`, `< 2ms` 로컬 즉시 차단)** 로컬 인텐트 클러스터 아카이브 화면을 바로 엽니다.
- **집중해서 끝까지 해결하는 일**:
  - **홍보성 SEO 노이즈 배제 및 1차 출처 검증**: 공식 웹 검색 API 호출 또는 로컬 네트워크 직접 수집을 통해 공식 요금표나 1차 근거가 없는 제휴 홍보글을 '근거 부족·미채택'으로 명확히 분류하고, 모든 `utm_* / aff / spm / gclid` 추적 파라미터를 제거하여 **한 페이지의 구조화 카드(핵심 결론 + 사실 충돌 시에만 빨간색 배지가 켜지는 비교 매트릭스 + 체크 가능한 단계별 플레이북 및 주의사항)** 로 정제합니다.
  - **2단계 로컬 인텐트 클러스터 축적**: **`1차 도메인 그룹 -> 2차 주제 클러스터 -> 챕터 및 트러블슈팅 하위 분기`** 구조로 로컬 SQLite에 자동 아카이빙하며, `Ctrl+K` 0-토큰 밀리초 단위 전문(Full-Text) 검색과 드래그 앤 드롭 병합을 지원합니다.
  - **듀얼 소울 PDF 및 정적 GitHub 인텐트 허브**: 메신저나 일반 뷰어에서 깔끔한 문서로 읽히면서 클라이언트로 드래그하면 `< 2ms` 만에 전체 트리가 살아나는 **듀얼 소울 PDF**, 그리고 원작자가 가이드를 업데이트할 때 **내가 체크한 진행도와 로컬 트러블슈팅 분기를 100% 보존하며 합쳐주는 `AnchorHub/1.0` 증분 동기화**를 제공합니다.

## 인터페이스 미리보기 (데스크톱 & 네이티브 Android)

### 데스크톱 (Windows / macOS / Linux · 시스템 트레이 상주 + `Alt+Space` 전역 단축키)
![AnchorSeek Desktop UI](docs/screenshots/anchorseek-pc-ui.jpg)

### 네이티브 Android (4x1 홈 위젯 + 텍스트 선택 즉시 검색 + 듀얼 소울 PDF 직접 가져오기)
![AnchorSeek Android UI](docs/screenshots/anchorseek-android-ui.jpg)

## 3가지 실전 활용 시나리오

### 1. 홍보성 글이 넘치는 검색어 —— 근거 없는 제휴 마케팅 글을 걸러내고 공식 수수료만 대조
"빠르게 부수입 버는 법"이나 플랫폼 수수료 비교처럼 기존 검색 엔진에서 낚시성 홍보글이 넘쳐나는 키워드를 검색할 때:
- 경찰청·공공기관의 사기 예방 공지와 각 플랫폼의 공식 수수료 규정을 1차 출처로 고정하여, 결론 첫 줄에 "검증 가능한 무자본 고수익 보장 항목은 확인되지 않음"을 명시하고 선입금·리워드 사기 유형을 `필수 주의(FATAL)` 카드로 경고합니다;
- 웹상에 반복 노출되는 "숏폼 제휴 홍보, 유료 설문, 게임 테스트 부업"처럼 공식 수수료 표가 확인되지 않는 홍보 페이지는 **근거 부족으로 미채택** 처리합니다;
- 공식 규정으로 확인 가능한 경로(Upwork `0%~15%` 변동 수수료, Fiverr `20%` 고정 수수료, 중고 거래 기본 수수료 상한 및 가입비 `0원` 공식 배달·공공 일자리 포털 등)만 비교 표와 실행 단계로 정리합니다.

### 2. 멀티 모델 교차 검증 —— 일치하는 사실은 깔끔하게 병합, 하드 팩트 충돌에만 빨간 경고등
**Gemini + OpenAI**(또는 **Qwen + Hunyuan**) 등 두 개 이상의 검색 엔진을 동시에 켜고 SaaS 요금제나 상장사 실적(`NVIDIA vs 텐센트` 또는 `Shopify` 이전 비용)을 검증할 때:
- 모델 간에 일치하는 수치와 공식 링크는 불필요한 모델 이름 태그 없이 하나의 셀로 깔끔하게 합쳐집니다;
- 한 모델은 월간 결제 기준 `\$39/월`, 다른 모델은 연간 결제 환산 `\$29/월~`을 인용하거나, `NVIDIA FY2027 Q3`(회계연도가 달력 기준보다 약 11개월 앞섬)와 일반 분기 실적 간의 시점 차이 및 사이트별 PER 산출 기준 차이가 발생할 때처럼 **핵심 사실이 충돌하는 셀에만 빨간색 `불일치(Conflict)` 캡슐**이 켜지며, 클릭 즉시 양쪽 모델이 인용한 웹페이지 원문과 링크를 대조할 수 있습니다.

### 3. Git처럼 가이드에 '트러블슈팅 패치'를 달고 무손실 증분 동기화하기
1. **설정 -> 구독 소스 탐색(GitHub 인텐트 라이브러리)** 탭에서 커뮤니티가 운영하는 정적 `index.json` 주소를 추가하고, 『엘든 링 — 백면 바레 퀘스트』나 서버 구축 가이드를 원클릭으로 가져와 1단계와 2단계를 체크하며 진행합니다.
2. 2단계에서 막히면 해당 단계 우측의 **이 단계에서 질문/트러블슈팅** 버튼을 눌러 *"장미 교회에 백면 NPC가 안 보이는데 왜 그런가요?"* 라고 질문합니다. 엔진이 현재 챕터와 단계 문맥을 자동으로 묶어 검색한 뒤, '피의 군주 모그를 먼저 처치하면 침입 사인이 영구 소멸함' 등의 원인을 진단하고 2단계 아래에 `↳ 트러블슈팅: 백면 NPC 실종 점검` 하위 분기를 깔끔하게 매답니다.
3. 며칠 뒤 GitHub 저장소 원작자가 3단계를 보완하고 신규 DLC 챕터를 추가했을 때 **↻ 증분 동기화**를 누르면, `source_node_id`를 기준으로 원작자의 새 챕터만 병합되고 **내가 체크해 둔 단계 표시와 직접 질문해 만든 로컬 트러블슈팅 분기는 100% 그대로 유지됩니다**.

## 3분 무료(`₩0`) 시작 가이드

AnchorSeek는 별도의 중개 계정 서버가 없으며 토큰을 판매하지 않습니다. 모든 API 키는 OS 하드웨어/시스템 보안 영역(Windows `DPAPI` / Android `Keystore` / 로컬 `AES-256-GCM`)에 암호화되어 저장되며 SQLite 메모리 DB에는 절대 기록되지 않습니다:

1. **완전 무료 경로 (`ECO` 절약 모드)**:
   - 로컬 **`Ollama`**(API 키 불필요) 또는 무료 공식 API(Google Gemini 무료 티어, Zhipu **`GLM-4-Flash`** 영구 무료 키 등)를 **⚙ 설정 -> 공식 인터페이스 및 무료/로컬 연산**에 입력하고 상단 모드를 **`ECO`** 로 전환하세요. 사용자 본인의 네트워크로 공개 웹페이지와 `/llms.txt`를 직접 수집·정제하므로 검색 API 추가 요금이 `0원`입니다.
2. **멀티 엔진 공식 심층 검색 (`PRO` 심층 모드)**:
   - **Google Gemini** (`google_search`), **OpenAI** (`/v1/responses` `web_search`), **Anthropic Claude** (`web_search_20250305`), **Alibaba Qwen**, **Tencent Cloud TokenHub** (`hy4-flash` / `hy4`, 신규 개통 시 모델당 100만 무료 체험 토큰 제공), **Volcengine Doubao**, **DeepSeek**(재판관 모델) 및 **OpenRouter**를 기본 지원합니다.
   - `/v1/responses` 실시간 SSE 스트리밍으로 다중 웹 검색 라운드 진행 상황을 중복 없이 표시하며, 채널별 개별 타임아웃(`30~600초`, 기본 `180초`) 설정과 즉시 취소를 지원합니다.

## 서버 없이 5단계로 나만의 GitHub 인텐트 허브 구축하기 (`hub-template/`)

저장소와 배포판 압축파일에는 백엔드 서버가 전혀 필요 없는 정적 허브 템플릿 **[`hub-template/`](hub-template/)** 이 기본 포함되어 있습니다:

1. 새 공개 GitHub 저장소를 만들고 `hub-template/` 폴더 안의 파일을 루트에 복사합니다.
2. `hub.meta.json`에서 허브 제목(`hub_title`)과 관리자 이름을 수정합니다.
3. AnchorSeek에서 정리한 클러스터를 **설정 -> 가져오기/내보내기 -> 공개용 클린 패키지 내보내기(`.anchor.json`)**(개인 프로필 슬롯과 구어체 원본 질문 자동 100% 제거)로 저장한 뒤 `packs/` 폴더에 넣습니다.
4. 로컬에서 `python3 scripts/build_index.py`(외부 패키지 의존성 제로 · 개인정보 유출 차단 및 `SHA-256` 해시 자동 생성)를 실행하거나, 그대로 `git push`하여 내장된 GitHub Actions가 자동으로 `index.json`을 빌드·커밋하게 합니다.
5. 생성된 `https://raw.githubusercontent.com/<사용자명>/<저장소명>/main/index.json`(또는 GitHub Pages / 정적 CDN 미러 링크)을 공유하면 누구나 AnchorSeek에서 원클릭으로 구독할 수 있습니다.

## 핵심 아키텍처 요약

| 모듈 | 기술 구현 |
| :--- | :--- |
| **Zero-CGO 단일 파일 데스크톱 코어** | 순수 Go 1.23(`modernc.org/sqlite` + `tetratelabs/wazero`). Windows 네이티브 시스템 트레이, `Alt+Space` 전역 단축키, Edge WebView2 앱 창을 통합하여 무거운 Electron 런타임 의존성을 제거. |
| **듀얼 연산 & SSE 심층 검색 하트비트** | **`ECO` 모드**(로컬 SERP 본문 추출 + 공식 도메인 `/llms.txt` 및 JSON-LD 직독 프로브)와 **`PRO` 모드**(7대 공식 네이티브 웹 검색 API + 2단계 교차 판정 및 SSE 검색 라운드 중복 제거 카운터). |
| **0-토큰 초고속 전문 검색 & 드래그 정리** | 좌측 사이드바 `Ctrl+K` **0-토큰 `< 2ms` 전문 검색**(제목, 비교 표 셀, 단계 본문, 출처 도메인 관통 검색 및 XSS 안전 DOM `TreeWalker` 하이라이트); 드래그 앤 드롭 클러스터 병합 시 `entities_json` 공식 URL 기억 무손실 합집합 처리. |
| **탈중앙 정적 구독 허브 (`AnchorHub/1.0`)** | 중앙 서버 제로. 미러 호환 상대 경로(`pack_url`) 해석, DNS 레벨 `ip.Unmap()` SSRF 방어, `8 MiB` 용량 제한, `SHA-256` 무결성 검증 및 로컬 분기·체크 상태를 보존하는 `SyncImportedAnchorPack` 구현. |
| **듀얼 소울 PDF (`0 KB` 폰트 용량 증가 제로)** | 시각 계층은 OS 네이티브 벡터 PDF 인쇄를 사용하여 내장 CJK 폰트 용량 증가 `0 KB`; 데이터 계층은 ISO-32000 규격 `zlib` + `SHA-256` `AnchorPack/1.0` 트레일러를 끝에 삽입하여 `< 2ms` 만에 무손실 복원. |
| **프라이버시 주권 & 온디맨드 LAN 동기화** | 외부 패키지는 `origin="imported"`로 격리되어 개인 3슬롯 프로필을 절대 오염시키지 않음(스냅샷 롤백 지원). LAN 동기화는 패널을 열었을 때만 임시 포트를 활성화하며, `X25519 + PBKDF2 + AES-256-GCM` 상호 인증(비밀번호 3회 오류 시 세션 즉시 차단) 및 `ULID + Tombstone`으로 PC와 Android 간 충돌 없는 양방향 병합 수행. |

## 빌드 및 설치

### 1. Windows / macOS / Linux 데스크톱
Releases에서 포터블 압축파일을 내려받아 `AnchorSeek.exe`를 바로 실행하거나, Go 1.23+ 환경에서 소스 코드로 직접 빌드할 수 있습니다(CGO 불필요):

```bash
# 전체 유닛 테스트 실행
CGO_ENABLED=0 go test -count=1 -v ./...

# Windows, macOS (Apple Silicon & Intel), Linux 단일 바이너리 크로스 빌드
make build-windows build-macos build-linux
```

### 2. 네이티브 Android 클라이언트
Releases에서 서명된 `AnchorSeek-v1.1.4-Android-Release.apk`(Android 8.0+ / `minSdk = 26` 지원)를 내려받아 설치하거나, Android Studio에서 `android/` 폴더를 열고 `./gradlew assembleRelease`를 실행하세요. **4x1 홈 화면 검색 위젯**, 브라우저·메신저 텍스트 선택 메뉴의 **AnchorSeek로 검색**, 듀얼 소울 `.pdf` 직접 가져오기, 로컬 Wi-Fi 기반 PC 양방향 암호화 동기화 및 GitHub 정적 인텐트 허브 구독을 모두 지원합니다.

## 라이선스

본 프로젝트는 **[Apache License 2.0](LICENSE)** 오픈소스 라이선스로 배포되며, 개인·학술·상업적 용도의 자유로운 사용, 수정 및 재배포를 허용합니다.
