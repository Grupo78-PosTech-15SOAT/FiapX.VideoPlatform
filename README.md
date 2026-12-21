# FIAP X: Plataforma de Processamento de Vídeos

Hackathon da Pós-Tech SOAT, Fase 5. É a evolução do protótipo `projeto-fiapx` (monólito síncrono) para uma arquitetura de **microsserviços em Go**, orientada a eventos com **RabbitMQ**, que processa vários vídeos em paralelo, não perde requisições em picos e notifica o usuário em caso de erro.

O usuário envia um ou mais vídeos e o sistema extrai os frames (1 por segundo) e gera um `.zip` para download.

📐 **Documentação de arquitetura:** [docs/arquitetura.md](docs/arquitetura.md)
🎬 **Roteiro do vídeo de apresentação:** [docs/roteiro-apresentacao.md](docs/roteiro-apresentacao.md)

## Visão geral

```
Navegador ──► Nginx (gateway + front) ──► auth-service ──► Postgres (auth_db)
                                     └──► video-service ──► Postgres (video_db + outbox), Redis, MinIO
                                                │ outbox → video.uploaded
                                                ▼
                                            RabbitMQ ──► processor-worker ×N (ffmpeg → zip → MinIO)
                                                ▲                │ video.processing/done/failed
                                                └────────────────┘
                                                ├──► video-service (atualiza status)
                                                └──► notification-service ──► e-mail (Mailpit)
Prometheus + Grafana coletam as métricas de todos os serviços e das filas.
```

| Requisito do desafio | Solução |
|---|---|
| Vários vídeos ao mesmo tempo | Fila + workers stateless escaláveis (`--scale`) com concorrência configurável |
| Não perder requisição em picos | Transactional Outbox, filas duráveis, publisher confirms, ack manual, retry com atraso e DLQ |
| Usuário e senha | auth-service (bcrypt + JWT) |
| Listagem de status por usuário | `GET /api/videos` (cache Redis) e tela com atualização automática |
| Notificação de erro | notification-service envia e-mail (Mailpit) |
| Persistência | PostgreSQL + MinIO (S3) |
| Escalabilidade | Serviços stateless, competing consumers, `SKIP LOCKED` no outbox |
| Testes / CI/CD | `go test` (unitários, HTTP e integração com ffmpeg), GitHub Actions com quality gate e publicação das imagens no GHCR |
| Monitoramento | Prometheus + Grafana (dashboard provisionado) |

## Como executar

Pré-requisito: **Docker** com Docker Compose v2.

```powershell
docker compose up -d --build
```

| Serviço | URL | Credenciais |
|---|---|---|
| **Aplicação** | http://localhost:8080 | crie uma conta na tela |
| Caixa de e-mails (Mailpit) | http://localhost:8025 | — |
| RabbitMQ (gestão) | http://localhost:15672 | `fiapx` / `fiapx` |
| MinIO (console) | http://localhost:9001 | `fiapx` / `fiapx-secret` |
| Grafana | http://localhost:3000 | `admin` / `admin` |
| Prometheus | http://localhost:9090 | — |

Escalar os workers durante um pico:

```powershell
docker compose up -d --scale processor-worker=5
```

Derrubar tudo (incluindo os volumes):

```powershell
docker compose down -v
```

As variáveis configuráveis estão em [.env.example](.env.example).

## API

Todas as rotas passam pelo gateway em `http://localhost:8080/api`. As rotas `/videos` exigem `Authorization: Bearer <token>`.

| Método | Rota | Descrição |
|---|---|---|
| `POST` | `/auth/register` | `{"name","email","password"}` → `201` |
| `POST` | `/auth/login` | `{"email","password"}` → `{"access_token","expires_at","user"}` |
| `POST` | `/videos` | multipart, campo `video` (aceita vários arquivos) → `202` com os vídeos em `PENDING` |
| `GET` | `/videos` | lista os vídeos do usuário com status (`PENDING`, `PROCESSING`, `DONE`, `FAILED`) |
| `GET` | `/videos/{id}` | detalhe de um vídeo |
| `GET` | `/videos/{id}/download` | baixa o zip (`409` se ainda não terminou) |

Exemplo com `curl`:

```bash
curl -s -X POST localhost:8080/api/auth/register -H 'Content-Type: application/json' \
  -d '{"name":"Ana","email":"ana@fiapx.com","password":"senha1234"}'

TOKEN=$(curl -s -X POST localhost:8080/api/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"ana@fiapx.com","password":"senha1234"}' | jq -r .access_token)

curl -s -X POST localhost:8080/api/videos -H "Authorization: Bearer $TOKEN" \
  -F video=@aula1.mp4 -F video=@aula2.mp4

curl -s localhost:8080/api/videos -H "Authorization: Bearer $TOKEN" | jq
curl -s -OJ localhost:8080/api/videos/<id>/download -H "Authorization: Bearer $TOKEN"
```

## Desenvolvimento

```powershell
go test ./... -cover        # testes (os de ffmpeg rodam se o binário estiver no PATH)
go vet ./...
```

Estrutura (Clean Architecture por serviço, em um monorepo):

```
cmd/                     main de cada serviço (composição e ciclo de vida)
internal/auth            domain · usecase · adapter (httpapi, postgres, security)
internal/video           domain · usecase (upload, status, outbox relay) · adapter (httpapi, postgres, cache, consumer)
internal/processor       usecase (pipeline) · adapter (ffmpeg, archive, publisher, consumer com retry)
internal/notification    usecase (mensagens) · adapter (smtp, consumer)
pkg/                     auth (JWT), httpx, messaging (topologia RabbitMQ), storage (MinIO), postgres, config, logger
db/init/                 scripts de criação dos bancos, usuários e tabelas
deploy/                  nginx, prometheus, grafana (datasource + dashboard)
web/                     front-end estático
.github/workflows/ci.yml pipeline de CI/CD
```
