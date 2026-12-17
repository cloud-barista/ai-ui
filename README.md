# ai-ui

> **프로토타입(PoC) 단계**: 이 저장소는 [AI-MCMP](https://github.com/cloud-barista/ai-mcmp) 1차년도 프로토타입입니다. 기능 · API · 설정은 바뀔 수 있습니다.

AI-MCMP 커뮤니티 AI-UI 프레임워크 팀이 개발하는 AI-MCMP의 웹 콘솔(통합 활용 포털)과 개방형 API Facade다. 멀티클라우드 GPU 위에 AI 서비스(GPU-VM → Runtime → Model → AI 응용)를 배포하고 운영하는 화면과, 그 화면과 외부 시스템이 쓰는 API를 담는다.

```
브라우저 ─▶ AI-Web (화면 + BFF, :8080) ─▶ AI-API (개방형 API Facade, :8081) ─▶ CB-Tumblebug :1323 · AI-App :8090
```

| 폴더 | 내용 | 문서 |
| --- | --- | --- |
| [`ai-api/`](ai-api) | 개방형 API Facade. AI-MCMP 프레임워크들의 API를 표준 규격 하나(`/v1/infra/*`, `/v1/app/*`)로 묶어 내보낸다. Go | [ai-api/README.md](ai-api/README.md), [OpenAPI 명세](ai-api/api/docs/swagger.yaml) |
| [`ai-web/`](ai-web) | 통합 활용 포털. 포털 화면(React)과 포털 전용 백엔드(BFF, `/api/v1`). BFF는 AI-API만 부른다. Go · TypeScript | [ai-web/README.md](ai-web/README.md), [BFF 설계 메모](ai-web/docs/bff.md) |

## 연결되는 프레임워크

| 프레임워크 | 역할 | 저장소 |
| --- | --- | --- |
| CB-Tumblebug | 멀티클라우드 GPU-VM 생성 · 제어 (infra) | https://github.com/cloud-barista/cb-tumblebug |
| AI-App | 추론 런타임 · 모델 · AI 응용 배포 (app) | https://github.com/cloud-barista/ai-app |

## 시작하기

AI-API와 AI-Web을 mock 모드로 띄우면 저장해 둔 응답으로 화면이 채워지고, 배포 · 기동 · 중지는 메모리에서 흉내 낸다. 실제 프레임워크에 붙이는 방법과 통합 시험 환경 배포(docker compose)는 각 폴더의 README에 있다. 터미널을 세 개 연다.

```bash
cd ai-api && cp -n .env.example .env && make run          # AI-API, mock, :8081
```

```bash
cd ai-web && cp -n .env.example .env && make run          # BFF, :8080 (AI-API를 부른다)
```

```bash
cd ai-web && make web-install && make web                 # 화면, http://localhost:5173
```

## 범위

이번 단계는 포털 화면, BFF, API Facade와 프레임워크별 어댑터까지다. 인증 · 인가(Keycloak)와 API Gateway(APISIX)는 다음 단계다.

## 라이선스

[Apache License 2.0](LICENSE)
