# crystal-gateway

Microservice Go *Control Plane & API Gateway* untuk **CRYSTAL.AI** (REST API, autentikasi JWT dan RBAC 3 peran, *masking* PII sebelum gRPC/DB/log, Redis *inference cache* dan *rate limiting*, gRPC HTTP/2 *client* + *Circuit Breaker*, *Canary traffic router* 0% sampai 100%, *Fairness Gate*, *1-Click Rollback*, serta *async buffered audit writer* ke PostgreSQL).

## Menjalankan Lokal
```powershell
# Mode produksi (membutuhkan PostgreSQL, Redis, dan crystal-ml-engine gRPC aktif)
go run ./cmd/server

# Mode dev cepat tanpa PostgreSQL/Redis lokal (tetap memakai gRPC ML Engine nyata)
$env:STORAGE_MODE="memory"; $env:CACHE_MODE="memory"; go run ./cmd/server
```

## Akun RBAC Default (*Seeded*, Tanpa Quick Login di UI)
| Peran | Email | Kata Sandi Default (dapat diubah via Env) | Env Override |
| :--- | :--- | :--- | :--- |
| `frontliner` | `frontliner@crystal.ai` | `CrystalFront!2026` | `SEED_FRONTLINER_PASSWORD` |
| `reviewer` | `reviewer@crystal.ai` | `CrystalReview!2026` | `SEED_REVIEWER_PASSWORD` |
| `admin` | `admin@crystal.ai` | `CrystalAdmin!2026` | `SEED_ADMIN_PASSWORD` |

## Verifikasi & Pengujian
```powershell
go vet ./...
go test -v ./...
go build -o bin/crystal-gateway.exe ./cmd/server
```

## Endpoint Utama
- Infrastruktur: `GET /healthz`, `GET /readyz`, `GET /metrics` (format Prometheus)
- Auth: `POST /api/v1/auth/login`, `GET /api/v1/auth/me`
- Scoring: `POST /api/v1/score`, `POST /api/v1/score/batch`, `GET /api/v1/applications`
- Keberatan UU PDP: `POST /api/v1/appeals`, `GET /api/v1/appeals`, `PATCH /api/v1/appeals/{id}/decide`
- Overview, Fairness & MLOps: `GET /api/v1/overview`, `GET /api/v1/models/card`, `GET /api/v1/fairness`, `GET /api/v1/mlops/drift`, `POST /api/v1/mlops/drift/simulate`, `POST /api/v1/mlops/retrain`, `GET /api/v1/mlops/retrain/{jobId}`, `PUT /api/v1/mlops/canary`, `POST /api/v1/mlops/promote`, `POST /api/v1/mlops/rollback`, `GET /api/v1/audit-logs`
