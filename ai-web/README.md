# AI-Web (AI-MCMP 통합 활용 포털)

> **프로토타입(PoC) 단계**: 이 코드는 [AI-MCMP](https://github.com/cloud-barista/ai-mcmp) 1차년도 프로토타입입니다. 기능 · API · 설정은 바뀔 수 있습니다.

AI-MCMP 커뮤니티 AI-UI 프레임워크 팀이 개발하는 AI-Web이다([ai-ui](https://github.com/cloud-barista/ai-ui) 저장소의 `ai-web/` 폴더). 포털 화면과 포털 전용 백엔드(BFF)를 한곳에 둔다. BFF는 같은 저장소의 [AI-API](../ai-api/README.md)(개방형 API Facade)를 부르고, [CB-Tumblebug](https://github.com/cloud-barista/cb-tumblebug) · [AI-App](https://github.com/cloud-barista/ai-app)은 AI-API가 부른다. 이 폴더는 AI-App 저장소처럼 Go 프로젝트를 최상위에 두고 화면을 `web/`에 둔다.

```
브라우저 → 화면(web) → BFF /api/v1 (:8080) → AI-API /v1 (:8081) → CB-Tumblebug :1323 · AI-App :8090
```

| 위치 | 내용 |
| --- | --- |
| `cmd/bff/` | BFF 시작점 |
| `internal/` | BFF 코드: `api`(HTTP), `portal`(서비스 합성 · 규칙 · 작업), `liveexec`(배포 · 기동 · 중지 순서), `aiapi`(AI-API 클라이언트), `tumblebug` · `aiapp`(자원 타입), `mockexec` · `mock` · `fixtures`(AI-API 없이 혼자 도는 mock 모드), `config`, `upstream` |
| `web/` | 포털 화면. React 19 · Vite · TypeScript ([web/README.md](web/README.md)) |
| [`docs/bff.md`](docs/bff.md) | BFF 모드, 설정, API, 규칙, 배포 실행기 |
| `.env.example` | 설정 견본. `.env` 하나를 로컬 실행과 docker compose가 같이 읽는다 |
| `Dockerfile` · `docker-compose.yml` | 통합 VM 배포용 컨테이너(화면 + BFF, 포트 8080) |
| `Makefile` | 자주 쓰는 명령 (`make help`) |

## 로그인

`BFF_AUTH_MODE=jwt`이면 BFF가 Keycloak OIDC(인가 코드 + PKCE)로 로그인을 처리한다. 토큰은 BFF 메모리의 세션에만 두고 브라우저에는 `httpOnly` 세션 쿠키만 준다(유휴 30분, 최대 8시간, 만료 30초 전 갱신). `/api/*`는 `/api/v1/status`를 뺀 모두 세션이 있어야 하고, 상태를 바꾸는 요청은 Origin을 확인한다. `/api/v1/me`와 `/api/v1/rbac/*`는 사용자의 토큰을 달아 AI-API로 넘긴다. 로그인은 `/auth/login`, 로그아웃은 POST `/auth/logout`이다. 설정은 [`docs/bff.md`](docs/bff.md).

로그인한 사용자의 권한에 따라 메뉴와 경로가 제한되고, "접근 관리"에서 역할 · 권한, 사용자 역할 배정, 감사 로그를 다룬다(`admin` 등 `/v1/rbac`을 쓸 수 있는 역할만 보임). 로그인이 꺼져 있으면(`off`) 모든 메뉴가 보인다.

## 로컬 실행

`ai-web/` 폴더에서 실행한다.

```bash
cp .env.example .env && chmod 600 .env   # 처음 한 번
(cd ../ai-api && make run)               # AI-API, mock 모드, :8081 (다른 터미널, 먼저)
make run                                 # BFF, api 모드, :8080
make web-install && make web             # 화면, :5173 (다른 터미널)
make test                                # BFF 테스트
```

AI-API가 mock이면 통합 시험 환경에서 받아 둔 응답으로 화면이 채워지고 배포 · 기동 · 중지는 AI-API 안에서 흉내 낸다. 실데이터는 AI-API를 live로 띄우면 된다(`../ai-api/README.md`). AI-API 없이 BFF만 보려면 `BFF_MODE=mock make run`.

## 통합 VM 배포 (docker compose)

통합 시험 환경(통합 VM)에서는 다른 프레임워크처럼 docker compose로 띄운다(AI-App `~/ai-app`, CB-Tumblebug `~/go/src/.../cb-tumblebug`). **AI-API(`~/ai-ui/ai-api`)를 먼저 띄운다.** 컨테이너 하나(`ai-web`)가 화면과 `/api/v1`을 8080 포트 하나로 내보내고, `host.docker.internal:8081`로 AI-API를 부른다.

| 파일 | 내용 |
| --- | --- |
| `Dockerfile` | web 빌드(node 22) → BFF 빌드(go 1.26) → 실행 이미지(alpine, 비루트 사용자, 헬스체크 `/api/v1/status`) |
| `docker-compose.yml` | 포트 `${AIWEB_PORT:-8080}`, `host.docker.internal`로 AI-API :8081에 붙음(AI-App과 같은 방식). 설정은 `.env`, AI-API 주소는 compose가 정함 |

1. 처음 한 번: AI-API를 띄울 때 받은 `~/ai-ui`를 같이 쓴다(아직 없으면 [AI-API README](../ai-api/README.md)대로 받는다). `.env`를 만들어 띄운다. CB-Tumblebug · AI-App 접속 계정은 AI-API의 `.env`에만 있으므로 여기서는 견본 그대로 써도 된다.

   ```bash
   cd ~/ai-ui/ai-web && cp -n .env.example .env && chmod 600 .env
   docker compose up -d --build          # make docker-up
   curl -s localhost:8080/api/v1/status  # aiApi.mode 로 AI-API 모드 확인
   ```

2. 고친 것 반영: `cd ~/ai-ui && git pull && cd ai-web && docker compose up -d --build`. AI-API도 바뀌었으면 AI-API를 먼저 올린다.

3. 실데이터 조회 · 실제 배포는 AI-API 쪽 설정이다(`~/ai-ui/ai-api/.env`의 `AIAPI_MODE`: 조회만은 `live`, 쓰기까지는 `live-write`). AI-Web은 바꿀 것이 없다. `live-write`는 실제 VM 생성 · 배포가 나가므로 시험용 GPU-VM이 정해진 뒤에만 쓴다.

4. 화면 보기: 보안 그룹에서 8080이 열리기 전에는 개발 PC에서 SSH 터널로 본다(개발 PC의 8080은 로컬 BFF와 겹칠 수 있어 18080을 쓴다).

   ```bash
   ssh -i <키 파일> -N -L 18080:localhost:8080 ubuntu@<통합 VM 주소>   # http://localhost:18080
   ```

로그는 `make docker-logs`, 내리기는 `make docker-down`이다. `.env`(접속 정보)와 `*.pem`은 저장소에 올리지 않는다.
