# crystal-gateway

Microservice Go *Control Plane & API Gateway* untuk **CRYSTAL.AI** (REST API, autentikasi JWT dan RBAC, *masking* PII, Redis *cache* dan *rate limiting*, *Canary traffic router*, *Fairness Gate*, *1-Click Rollback*, serta *async buffered audit writer* ke PostgreSQL).

## Status
- Stub gRPC (`gen/creditriskpb/`) sudah ter-generate dari `crystal-proto`.
- Implementasi REST API dan layanan inti dijadwalkan pada **Sprint 3**.

## Verifikasi Saat Ini
```powershell
go mod tidy
go build ./gen/...
```
