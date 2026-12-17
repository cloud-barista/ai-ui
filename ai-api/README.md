# AI-API (AI-MCMP 개방형 API Facade)

> **프로토타입(PoC) 단계**: 이 코드는 [AI-MCMP](https://github.com/cloud-barista/ai-mcmp) 1차년도 프로토타입입니다. 기능 · API · 설정은 바뀔 수 있습니다.

AI-MCMP 커뮤니티 AI-UI 프레임워크 팀이 개발하는 AI-API다([ai-ui](https://github.com/cloud-barista/ai-ui) 저장소의 `ai-api/` 폴더). AI-MCMP를 이루는 프레임워크들의 API를 표준 규격 하나로 묶어 내보내는 개방형 API Facade다(설계서 TM-AI-MCMP-02 4장). Facade와 프레임워크별 어댑터에 더해 Keycloak 토큰 검증과 역할 기반 인가(`/v1/rbac`)를 한다. API Gateway(APISIX)는 설계만 있고 구현은 다음 단계다.

```
포털 BFF(AI-Web) · CLI · MCP · 외부 시스템 ─▶ AI-API :8081 ─▶ CB-Tumblebug :1323 (infra)
                                                       └─▶ AI-App :8090 (app)
```

뒤에 붙는 프레임워크는 [CB-Tumblebug](https://github.com/cloud-barista/cb-tumblebug)(GPU-VM 생성 · 제어)와 [AI-App](https://github.com/cloud-barista/ai-app)(런타임 · 모델 · AI 응용 배포)이다. 포털 BFF는 같은 저장소의 [AI-Web](../ai-web/README.md)이다.

| 위치 | 내용 |
| --- | --- |
| `cmd/ai-api/` | 시작점 |
| `internal/api/` | Facade 경로(`/v1/infra/*`, `/v1/app/*`), 표준 봉투, 오류 매핑, 비밀값 가리기 |
| `internal/tumblebug/`, `internal/aiapp/` | 프레임워크별 어댑터 (요청 변환, 응답 표준화, 오류 매핑) |
| `internal/authz/` | 토큰 검증(go-oidc, JWKS), 역할 · 권한 정책(메서드 + 경로), 정책 저장소 |
| `internal/keycloak/` | Keycloak 관리 API 클라이언트(`ai-api` 서비스 계정): 사용자 · 역할 부여 · 이벤트 조회 |
| `internal/mock/`, `internal/fixtures/` | mock 모드: 통합 시험 환경에서 받아 둔 응답과 쓰기 흉내(노드 생성, 배포 진행, 내리기) |
| `api/docs/swagger.yaml` | 경로 명세 (OpenAPI 3.0) |
| `.env.example` | 설정 견본. CB-Tumblebug · AI-App 접속 계정은 AI-API에만 둔다 |

## 규격 (설계서 TM-AI-MCMP-02 4-2)

- 경로 `/v1/{domain}/{resource}[/{id}[/{action}]]`, 상태 전이는 `/{id}/{action}` POST
- 응답은 모두 `{data, meta{traceId, mode, total?}, error{code, message, details?}}` 봉투. `X-Trace-Id`를 받으면 그대로 쓰고 Tumblebug에도 넘긴다(호출마다 뒤에 번호를 붙임. Tumblebug는 같은 id가 두 번 오면 거절한다)
- 오류: 400 `VALIDATION`, 404 `NOT_FOUND`, 501 `NOT_ENABLED`(쓰기 꺼짐), 프레임워크가 거절하면 그 상태 코드와 메시지 그대로 `UPSTREAM_REJECTED`, 프레임워크 장애 502 `UPSTREAM_ERROR`, 504 `UPSTREAM_TIMEOUT`

| 메서드 · 경로 | 하는 일 |
| --- | --- |
| GET `/v1/status` | 모드, 쓰기 허용 여부, Tumblebug · AI-App 상태 |
| GET `/v1/infra/connections`, `/v1/infra/nodes`, `/v1/infra/infras/{infra}/nodes/{node}`, `/v1/infra/specs/{spec}` | 조회 |
| POST `/v1/infra/infras/{infra}/node-groups/review`, `/node-groups` | 노드 그룹 추가 검토 · 생성 (생성은 VM이 준비될 때까지 응답을 붙잡음). `zone`으로 리전 안의 zone을 고를 수 있음. 실패하면 노드가 Failed로 남고, 노드 조회의 `failure.class`(`ZoneCapacity` · `RegionCapacity` · `AccountQuota` …)로 이유를 앎 |
| POST `/v1/infra/infras/{infra}/nodes/{node}/{suspend\|resume\|reboot\|terminate}` | 노드 제어 |
| DELETE `/v1/infra/infras/{infra}/nodes/{node}` | 노드 기록 삭제 (terminate 뒤 Terminated로 남은 기록). `?force=true`는 생성에 실패한(Failed) 노드의 기록만 terminate 없이 지움. 다른 상태면 409 — 실행 중인 VM의 기록만 지워 VM과 비용이 남는 일을 막음 |
| DELETE `/v1/infra/infras/{infra}/node-groups/{group}/security-group` | 노드 그룹의 보안 그룹(`{infra}-{group}`) 삭제. 노드가 지워져도 남는 것이라 따로 지움. 그 그룹에 노드가 남아 있으면 409 |
| GET `/v1/app/runtimes`, `/v1/app/models?q=&runtimeId=&…`, `/v1/app/models/{id}`, `/v1/app/apps` | 카탈로그. `q`는 걸러진 카탈로그 전체에서 이름 검색 |
| GET `/v1/app/deployments`, `/{id}`, `/{id}/progress`, `/{id}/logs` | 배포 조회. 기록에 env · compose 원문은 없음, 로그의 키 · 비밀번호는 가림 |
| POST `/v1/app/deployments`, `/{id}/redeploy`, DELETE `/{id}` | 배포, 같은 요청 다시 보내기(env 일부만 바꾸고 나머지는 AI-API 안에 둠), 내리기 |
| GET `/v1/app/endpoints`, POST `/v1/app/endpoints/api-key` | 주소(키는 끝 4자리), 키 원문(no-store, 로그에는 본 사실만) |

## 인증 · 인가

`AIAPI_AUTH_MODE=jwt`이면 `/v1/status`(헬스체크)를 뺀 모든 요청에 Keycloak이 발급한 `Authorization: Bearer` 토큰이 있어야 한다. 서명은 JWKS로, 발급자 · 만료는 토큰 클레임으로 검증하고, 토큰의 역할이 가진 권한(메서드 + 경로)에 요청이 맞아야 통과한다. 토큰이 없거나 틀리면 401 `UNAUTHENTICATED`, 권한이 없으면 403 `FORBIDDEN`. 기본값 `off`는 아무것도 검사하지 않는다(로컬 개발용).

- 권한의 경로는 `/v1/`로 시작하고, `*`는 한 구간, 마지막 `**`는 나머지 전체다. 메서드는 대문자 또는 `*`.
- 처음 기동 때 `internal/authz/default-permissions.json`(`admin` · `operator` · `developer`)으로 정책 파일(`AIAPI_PERMISSIONS_FILE`)을 만들고, 이후에는 `/v1/rbac`로 바꾼다. `admin` 역할은 바꾸거나 지울 수 없다.
- 역할은 Keycloak realm 역할이고, 사용자 · 역할 부여 · 감사 이벤트는 `ai-api` 서비스 계정(client credentials)으로 Keycloak 관리 API를 불러 처리한다.

| 메서드 · 경로 | 하는 일 |
| --- | --- |
| GET `/v1/me` | 로그인한 사용자의 이름 · 역할 · 권한 (로그인만 되어 있으면 호출 가능) |
| GET · POST `/v1/rbac/roles`, GET · PUT · DELETE `/v1/rbac/roles/{name}` | 역할과 권한 조회 · 생성 · 수정 · 삭제 |
| GET `/v1/rbac/users`, `/v1/rbac/users/{id}` | 사용자 조회 |
| PUT `/v1/rbac/users/{id}/roles` | 사용자의 역할을 최종 상태로 지정 (실패하면 되돌림, 자기 `admin` 역할은 뺄 수 없음 409 `SELF_LOCKOUT`) |
| GET `/v1/rbac/audit?kind=login\|admin` | Keycloak 로그인 · 관리 이벤트 |

오류: 409 `ROLE_PROTECTED` · `SELF_LOCKOUT` · `CONFLICT`, 인증이 꺼져 있거나 Keycloak 연결이 없으면 501 `NOT_ENABLED`. Keycloak 관리 이벤트의 행위자는 서비스 계정으로 남으므로, 사람 계정은 AI-API 로그의 `rbac change`(`actor`)에 따로 남긴다.

## 실행

`ai-api/` 폴더에서 실행한다.

```bash
cp .env.example .env && chmod 600 .env   # 처음 한 번
make run                                 # mock 모드, :8081
make test
```

| 환경변수 | 기본값 | 뜻 |
| --- | --- | --- |
| `AIAPI_MODE` | `mock` | `mock`: 받아 둔 응답, 쓰기는 흉내 · `live`: 실제 프레임워크 API, 조회만(쓰기는 501) · `live-write`: 실제 프레임워크 API, 쓰기까지 (실제 VM 생성 · 배포, CSP 비용) |
| `AIAPI_ADDR` | `:8081` | 듣는 주소 |
| `NS_ID` | `gpu-vm` | 요청에 `?ns=`가 없을 때의 Tumblebug 네임스페이스 |
| `TB_URL`, `TB_API_USERNAME`, `TB_API_PASSWORD` | `http://localhost:1323/tumblebug` | Tumblebug Basic 인증 (live 필수) |
| `AIAPP_URL`, `AIAPP_AUTH_TOKEN` | `http://localhost:8090/aiapp` | AI-App (토큰은 있으면 붙임) |
| `AIAPI_AUTH_MODE` | `off` | `off` · `jwt` (위 인증 · 인가) |
| `AIAPI_AUTH_ISSUER`, `AIAPI_AUTH_JWKS_URL`, `AIAPI_AUTH_AUDIENCE` | 없음 | 토큰 발급자, 공개키 주소, (선택) 대상. `jwt`에서 앞의 둘은 필수 |
| `AIAPI_PERMISSIONS_FILE` | `permissions.json` | 역할 정책 JSON 파일(쓰기 가능한 경로). 없으면 기본 정책으로 만듦 |
| `AIAPI_KEYCLOAK_URL`, `AIAPI_KEYCLOAK_REALM`(`ai-mcmp`), `AIAPI_KEYCLOAK_CLIENT_ID`(`ai-api`), `AIAPI_KEYCLOAK_CLIENT_SECRET` | URL · 시크릿은 없음 | `/v1/rbac`이 쓰는 Keycloak 관리 API 접속 (`ai-api` 서비스 계정). URL을 주면 시크릿도 필요 |
| `AIAPI_MOCK_SPEED` | `1` | mock 대기 배율 |
| `AIAPI_MOCK_SOLD_OUT` | 없음 | mock에서 재고 부족을 흉내 냄. 쉼표로 `specId@zone`(그 zone만) 또는 `specId`(리전 전체). 예: `aws+us-east-1+g6.2xlarge@us-east-1a` |
| `AIAPI_UPSTREAM_TIMEOUT_SECONDS` | `30` | 프레임워크 API 타임아웃 (노드 그룹 생성은 30분) |

통합 시험 환경(통합 VM)에 붙여 실데이터를 보려면 SSH 터널(1323 · 8090)을 열고 `.env`의 `AIAPI_MODE=live`로 바꾼다. 실제 쓰기는 `live-write`이며, 시험용 GPU-VM이 정해진 뒤에만 쓴다.

## 통합 VM 배포 (docker compose)

`ai-ui` 저장소를 한 번 받아 `~/ai-ui/ai-api`에서 다른 프레임워크처럼 docker compose로 띄운다. 컨테이너는 `host.docker.internal`로 같은 호스트의 Tumblebug(1323) · AI-App(8090)에 붙는다. AI-Web(`~/ai-ui/ai-web`)보다 먼저 띄운다.

```bash
cd ~ && git clone https://github.com/cloud-barista/ai-ui.git ai-ui     # 처음 한 번 (~/ai-ui는 비어 있어야 함, AI-Web과 같이 씀)
cd ~/ai-ui/ai-api && cp -n .env.example .env && chmod 600 .env && vi .env   # AIAPI_MODE=live, TB 계정
docker compose up -d --build && curl -s localhost:8081/v1/status      # make docker-up
```

고친 것 반영은 `cd ~/ai-ui && git pull && cd ai-api && docker compose up -d --build`. AI-Web도 바뀌었으면 AI-API를 먼저 올린 뒤 AI-Web을 올린다. `.env`만 바꿨으면 `docker compose up -d`로 컨테이너를 다시 만든다(`restart`는 바뀐 `.env`를 읽지 않는다).

`AIAPI_AUTH_MODE`가 `off`이면 AI-API는 인증하지 않는다. 그 경우 보안 그룹에서 8081을 외부에 열지 않는다(AI-Web 컨테이너는 같은 호스트에서 붙는다). Keycloak까지 한 번에 설치하는 방법은 [ai-adm](https://github.com/cloud-barista/ai-adm)의 `aimcmp install`이다.
