# FIAP X: Plataforma de Processamento de Vídeos

[![CI](https://github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/actions/workflows/ci.yml)
[![Quality Gate](https://sonarcloud.io/api/project_badges/measure?project=Grupo78-PosTech-15SOAT_FiapX.VideoPlatform&metric=alert_status)](https://sonarcloud.io/summary/new_code?id=Grupo78-PosTech-15SOAT_FiapX.VideoPlatform)

Hackathon da Pós-Tech SOAT, Fase 5. É a evolução do protótipo `projeto-fiapx` (monólito síncrono) para uma arquitetura de **microsserviços em Go**, orientada a eventos com **RabbitMQ**, que processa vários vídeos em paralelo, não perde requisições em picos e notifica o usuário em caso de erro.

O usuário envia um ou mais vídeos e o sistema extrai os frames (1 por segundo) e gera um `.zip` para download.

📐 **Documentação de arquitetura:** [docs/arquitetura.md](docs/arquitetura.md)
🎬 **Roteiro do vídeo de apresentação:** [docs/roteiro-apresentacao.md](docs/roteiro-apresentacao.md)

## Entrega

| Item | Link |
|---|---|
| Repositório | https://github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform |
| Vídeo de apresentação | _a definir_ |
| Documentação de arquitetura | [docs/arquitetura.md](docs/arquitetura.md) |
| Scripts de criação do banco | [db/init/](db/init/) |
| Imagens publicadas (GHCR) | https://github.com/orgs/Grupo78-PosTech-15SOAT/packages |

### Integrantes (Grupo 78)

| Nome | GitHub |
|---|---|
| Enrico Gollner | [@EnricoGollner](https://github.com/EnricoGollner) |
| José Henrique Martins Dotta | [@JoseMD12](https://github.com/JoseMD12) |
| Julia Aparecida dos Santos Soares | [@JuliaSSoares](https://github.com/JuliaSSoares) |
| Lucas de Sena Bastos | [@lucasdesena](https://github.com/lucasdesena) |
| Mateus Lecchi | [@MateusLecchiDev](https://github.com/MateusLecchiDev) |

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
| Escalabilidade | Kubernetes com KEDA (workers pelo tamanho da fila) e HPA (APIs por CPU); serviços stateless, competing consumers, `SKIP LOCKED` no outbox |
| Testes | `go test -race`: unitários, HTTP, integração com ffmpeg e com PostgreSQL/Redis reais via Testcontainers; cobertura ≥ 75% (mesmas exclusões do Sonar) |
| CI/CD | GitHub Actions: lint, govulncheck, testes, quality gate do SonarCloud, scan Trivy e publicação multi-arch das imagens no GHCR ([detalhes](#cicd)) |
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

### Kubernetes (kind + Helm + KEDA)

Pré-requisitos: **Docker**, **kind**, **kubectl** e **helm** no PATH. As portas são as mesmas do Compose, então derrube-o antes (`docker compose down`).

```powershell
./scripts/k8s.ps1             # imagens publicadas no GHCR (latest); -Tag 0.1.0 para uma release
./scripts/k8s.ps1 -Build      # imagens construídas a partir do código local
./scripts/k8s.ps1 -Remover    # apaga o cluster
```

O script cria o cluster, instala metrics-server e KEDA, publica os ConfigMaps gerados de `db/init`, `web` e `deploy/grafana` e instala o chart [deploy/helm/fiapx](deploy/helm/fiapx). Aplicação, Mailpit, RabbitMQ e Grafana ficam nos mesmos endereços da tabela acima; Prometheus e o console do MinIO só por `kubectl -n fiapx port-forward`.

Para ver os workers escalando durante um pico:

```powershell
kubectl -n fiapx get hpa,pods -w
./scripts/pico.ps1 -Video C:\videos\aula.mp4 -Quantidade 20   # em outro terminal
```

O chart não tem senhas padrão: as de demonstração (as mesmas do Compose) ficam em `values-local.yaml`. Em outro ambiente, informe `secrets.*` com valores próprios.

#### Instalando o chart sem o script

O chart **depende de cinco ConfigMaps** criados fora dele, porque o Helm não lê arquivos fora da pasta do chart e os scripts do banco, o front-end e o dashboard são os mesmos usados pelo Compose. Num cluster existente (Kubernetes ≥ 1.30, com KEDA e metrics-server instalados):

```bash
kubectl create namespace fiapx
kubectl -n fiapx create configmap fiapx-db-init             --from-file=db/init
kubectl -n fiapx create configmap fiapx-web                 --from-file=web
kubectl -n fiapx create configmap fiapx-grafana-datasources --from-file=deploy/grafana/provisioning/datasources
kubectl -n fiapx create configmap fiapx-grafana-providers   --from-file=deploy/grafana/provisioning/dashboards
kubectl -n fiapx create configmap fiapx-grafana-dashboards  --from-file=deploy/grafana/dashboards
helm upgrade --install fiapx deploy/helm/fiapx -n fiapx -f deploy/helm/fiapx/values-local.yaml --set-string image.tag=0.1.0 --wait
```

Sem esses ConfigMaps os pods do Postgres, do gateway e do Grafana ficam presos em `ContainerCreating`. Para só renderizar os manifestos com um Helm antigo (que assume Kubernetes 1.29), passe a versão do cluster: `helm template fiapx deploy/helm/fiapx -f deploy/helm/fiapx/values-local.yaml --kube-version 1.30.0`.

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
go test ./... -race -cover  # testes (os de ffmpeg rodam se o binário estiver no PATH)
go vet ./...
```

Os testes de integração dos repositórios (PostgreSQL com os scripts reais de `db/init` e Redis) sobem contêineres com **Testcontainers** e precisam do Docker em execução; sem Docker, eles são ignorados. No Windows com Docker Desktop pode ser necessário desativar o Ryuk:

```powershell
$env:TESTCONTAINERS_RYUK_DISABLED="true"; go test ./... -race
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
deploy/                  nginx, prometheus, grafana (datasource + dashboard), helm (chart), k8s (cluster kind)
web/                     front-end estático
.github/workflows/ci.yml pipeline de CI/CD
```

## CI/CD

O pipeline ([.github/workflows/ci.yml](.github/workflows/ci.yml)) roda em todo PR e push para `develop`/`main` e em tags `v*`:

| Etapa | O que verifica |
|---|---|
| Lint e testes | `gofmt`, `go vet`, `govulncheck`, `go test -race` (inclui integração com Testcontainers) e cobertura ≥ 75% (mesmas exclusões do Sonar) |
| SonarCloud | Quality gate (bugs, vulnerabilidades, code smells, duplicação e cobertura do código novo) |
| Validar docker-compose | `docker compose config` do `docker-compose.yml` e do `docker-compose.prod.yml` |
| Kubernetes (Helm + kind) | `helm lint`, deploy em um cluster kind com as imagens do commit e teste ponta a ponta ([scripts/smoke.sh](scripts/smoke.sh)) |
| Imagem `<serviço>` | Build da imagem, scan **Trivy** (bloqueia vulnerabilidade CRITICAL com correção disponível) e, quando aplicável, push multi-arch (amd64/arm64) |

O que é publicado em cada evento:

| Evento | Publica? | Tags |
|---|---|---|
| PR ou push na `develop` | Não (só testes, build e scan) | — |
| Push na `main` | Sim | `latest`, `sha-<commit curto>` |
| Tag `vX.Y.Z` | Sim | `X.Y.Z`, `X.Y`, `sha-<commit curto>` |

As imagens são públicas no GitHub Container Registry:

- `ghcr.io/grupo78-postech-15soat/fiapx-auth-service`
- `ghcr.io/grupo78-postech-15soat/fiapx-video-service`
- `ghcr.io/grupo78-postech-15soat/fiapx-processor-worker`
- `ghcr.io/grupo78-postech-15soat/fiapx-notification-service`

Para subir o ambiente com as imagens publicadas, sem build local, use o [docker-compose.prod.yml](docker-compose.prod.yml) (projeto `fiapx-prod`; derrube antes o ambiente de desenvolvimento, pois as portas são as mesmas):

```powershell
docker compose -f docker-compose.prod.yml up -d                            # latest
$env:IMAGE_TAG="0.1.0"; docker compose -f docker-compose.prod.yml up -d    # release específica
```

```bash
IMAGE_TAG=0.1.0 docker compose -f docker-compose.prod.yml up -d
```

## Fluxo de contribuição

- `develop` é a branch de integração; `main` é a branch de entrega (padrão do repositório).
- Crie a branch a partir da `develop` e abra o PR **para a `develop`**. Apenas PRs de release vão para a `main`.
- Ambas as branches são protegidas: PR obrigatório, 1 aprovação de um membro da organização (aprovações caem a cada novo push), checks obrigatórios verdes e regras valendo também para administradores.
- Merge somente por **squash**; a branch é apagada após o merge.
- Release: PR `develop` → `main` e, após o merge, tag `vX.Y.Z` na `main` (`git tag v0.1.0 && git push origin v0.1.0`), que publica as imagens versionadas.
