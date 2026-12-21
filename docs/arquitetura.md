# Arquitetura — FIAP X Video Platform

## 1. Contexto

O protótipo apresentado aos investidores (`projeto-fiapx/main.go`) é um monólito Go de um único arquivo que processa o vídeo **dentro da requisição HTTP**, guarda tudo em disco local, não tem autenticação, banco de dados, testes nem observabilidade. A nova versão precisa:

| Requisito | Como foi atendido |
|---|---|
| Processar vários vídeos ao mesmo tempo | Upload de vários arquivos por requisição; workers stateless consumindo uma fila, com concorrência interna (`WORKER_CONCURRENCY`) e réplicas (`--scale processor-worker=N` no Compose, **KEDA** escalando pelo tamanho da fila no Kubernetes) |
| Não perder requisições em picos | Upload responde `202` após gravar no storage + **Transactional Outbox** no Postgres; filas e mensagens **duráveis**; **publisher confirms**; **ack manual** só após o resultado publicado; retry com atraso; DLQ |
| Proteção por usuário e senha | `auth-service` com senha em **bcrypt** e **JWT** (HS256) validado pelo `video-service`; rate limit no gateway para `/api/auth` |
| Listagem de status por usuário | `GET /api/videos` filtrado pelo `sub` do token, com cache Redis |
| Notificação em caso de erro | `notification-service` consome `video.failed` e envia e-mail (Mailpit em dev); sucesso também é notificado (configurável) |
| Persistência | PostgreSQL (database-per-service) + MinIO (S3) para os arquivos |
| Escalabilidade | Serviços stateless, storage externo, competing consumers, relay com `SKIP LOCKED` (suporta réplicas); no Kubernetes (Helm), **HPA** por CPU nas APIs e **KEDA** pela fila `video.process` no worker |
| Qualidade | Clean Architecture por serviço; testes unitários, HTTP, integração com ffmpeg e com PostgreSQL/Redis reais (Testcontainers); cobertura ≥ 75% (mesmas exclusões do Sonar); quality gate do SonarCloud |
| CI/CD | GitHub Actions: gofmt, vet, govulncheck, testes com `-race`, SonarCloud, validação dos compose, deploy em kind com Helm + teste ponta a ponta, scan Trivy e build/push multi-arch das imagens no GHCR (seção 12) |
| Monitoramento | Prometheus + Grafana com dashboard provisionado (filas, throughput, latência, erros) |

## 2. Visão de contêineres (C4 — nível 2)

```mermaid
flowchart LR
    user([Usuário / Investidor])

    subgraph edge[Borda]
        gw[Nginx Gateway<br/>front-end estático + reverse proxy<br/>rate limit /api/auth]
    end

    subgraph services[Microsserviços Go]
        auth[auth-service<br/>cadastro, login, JWT]
        video[video-service<br/>upload, status, download<br/>outbox relay + consumer de status]
        worker[processor-worker ×N<br/>ffmpeg → zip]
        notif[notification-service<br/>e-mail]
    end

    subgraph data[Dados]
        pgauth[(PostgreSQL<br/>auth_db)]
        pgvideo[(PostgreSQL<br/>video_db + outbox)]
        redis[(Redis<br/>cache de status)]
        minio[(MinIO / S3<br/>vídeos e zips)]
    end

    mq{{RabbitMQ<br/>exchange video.events}}
    smtp[Mailpit / SMTP]

    subgraph obs[Observabilidade]
        prom[Prometheus] --> graf[Grafana]
    end

    user -->|HTTPS| gw
    gw -->|/api/auth| auth
    gw -->|/api/videos| video
    auth --> pgauth
    video --> pgvideo
    video --> redis
    video -->|stream upload/download| minio
    video -->|video.uploaded<br/>via outbox| mq
    mq -->|video.process| worker
    worker -->|baixa vídeo / envia zip| minio
    worker -->|video.processing / done / failed| mq
    mq -->|video.status| video
    mq -->|notification.events| notif
    notif --> smtp
    prom -.scrape /metrics.-> auth & video & worker & notif & mq
```

### Responsabilidades

| Serviço | Responsabilidade | Dono dos dados |
|---|---|---|
| **gateway** (Nginx) | Ponto único de entrada, serve o front-end, roteia `/api/*`, streaming de upload sem buffer, rate limit no login | — |
| **auth-service** | Cadastro e login; emite JWT com `sub`, `email`, `name` | `auth_db.users` |
| **video-service** | Recebe uploads (multipart em streaming direto para o MinIO), registra o vídeo + evento no outbox, lista status, entrega o zip; consome eventos de status e atualiza o banco | `video_db.videos`, `video_db.outbox` |
| **processor-worker** | Consome `video.process`, baixa o vídeo, extrai frames (ffmpeg, 1 fps), gera o zip, envia ao storage e publica o status | stateless |
| **notification-service** | Consome `video.done`/`video.failed` e envia e-mail | stateless |

## 3. Fluxo principal

```mermaid
sequenceDiagram
    autonumber
    actor U as Usuário
    participant G as Gateway
    participant V as video-service
    participant S as MinIO
    participant DB as Postgres (video_db)
    participant Q as RabbitMQ
    participant W as processor-worker
    participant N as notification-service

    U->>G: POST /api/videos (multipart, Bearer JWT)
    G->>V: stream
    V->>S: PutObject (streaming)
    V->>DB: BEGIN; INSERT videos (PENDING); INSERT outbox; COMMIT
    V-->>U: 202 Accepted {id, status: PENDING}

    loop a cada 1s (OutboxRelay)
        V->>DB: SELECT ... FOR UPDATE SKIP LOCKED
        V->>Q: publish video.uploaded (persistente, aguarda confirm)
        V->>DB: UPDATE outbox SET published_at
    end

    Q->>W: deliver video.process (prefetch = concorrência)
    W->>Q: video.processing
    W->>S: download vídeo
    W->>W: ffmpeg -vf fps=1 → PNGs → zip
    W->>S: upload zips/{user}/{video}.zip
    W->>Q: video.done (frames, zip_key)
    W->>Q: ack

    Q->>V: video.status → UPDATE videos SET status=DONE; invalida cache
    Q->>N: notification.events → e-mail "seu vídeo está pronto"

    U->>G: GET /api/videos (polling a cada 3s)
    U->>G: GET /api/videos/{id}/download
    G->>V: stream do zip a partir do MinIO
```

## 4. Garantias contra perda de requisições

1. **O upload só é confirmado depois de persistido.** O arquivo vai para o MinIO e o registro + evento são gravados na **mesma transação** (Transactional Outbox). Se o RabbitMQ estiver fora do ar ou sobrecarregado, o upload continua sendo aceito e o evento é publicado quando o broker voltar. Os serviços reconectam sozinhos, sem reiniciar. *Validado: com o RabbitMQ parado, 3 uploads retornaram 202 e ficaram no outbox; ao religar, os 3 foram processados em 7s.*
2. **Falhas parciais são compensadas.** Se o banco falhar depois do upload, o objeto órfão é removido do storage.
3. **Publisher confirms.** O relay só marca o evento como publicado depois do ack do broker.
4. **Filas e mensagens duráveis.** Sobrevivem a reinício do RabbitMQ (volume persistente).
5. **Ack manual e prefetch.** O worker só confirma a mensagem depois de publicar o resultado. Se o worker cair no meio, a mensagem volta para a fila e outro worker processa (at-least-once). O processamento é idempotente (o mesmo `zip_key` é sobrescrito).
6. **Retry com atraso.** Falhas transitórias (storage, rede) são republicadas em `video.process.retry` (TTL 15s → volta para `video.process`), até 3 tentativas. Falhas permanentes (vídeo corrompido) não são retentadas.
7. **DLQ.** Mensagens malformadas ou inválidas (ex.: status desconhecido) vão para `video.dlq` para análise, sem travar a fila. Falhas de envio de e-mail são republicadas em `notification.events.retry` (TTL 15s → volta só para `notification.events`) até 5 tentativas (`NOTIFY_MAX_ATTEMPTS`) e depois vão para a DLQ. Falhas transitórias ao gravar status (Postgres fora) voltam para `video.status` sem limite, para nenhum status se perder durante a indisponibilidade.
8. **Idempotência do status.** O `UPDATE` só altera vídeos que não estejam em estado final, então eventos duplicados ou fora de ordem não regridem o status.
9. **Back-pressure natural.** Em picos, a fila cresce e os workers consomem no ritmo deles. A profundidade da fila aparece no Grafana e é o sinal que o KEDA usa para escalar os workers no Kubernetes (seção 9).

## 5. Topologia de mensageria

```mermaid
flowchart LR
    ex{{video.events<br/>topic}}
    dlx{{video.dlx<br/>fanout}}
    ex -- video.uploaded --> q1[video.process]
    ex -- "video.processing<br/>video.done<br/>video.failed" --> q2[video.status]
    ex -- "video.done<br/>video.failed" --> q3[notification.events]
    retry[video.process.retry<br/>TTL 15s] -- dead-letter<br/>video.uploaded --> ex
    nretry[notification.events.retry<br/>TTL 15s] -- dead-letter<br/>exchange padrão --> q3
    q1 & q2 & q3 -- nack sem requeue --> dlx --> dlq[video.dlq]
```

## 6. Máquina de estados do vídeo

```mermaid
stateDiagram-v2
    [*] --> PENDING: upload aceito (202)
    PENDING --> PROCESSING: worker iniciou
    PROCESSING --> PROCESSING: retry (falha transitória)
    PROCESSING --> DONE: zip gerado
    PROCESSING --> FAILED: falha permanente ou 3ª tentativa
    DONE --> [*]
    FAILED --> [*]: e-mail ao usuário
```

## 7. Arquitetura interna de cada serviço (Clean Architecture)

```
internal/<serviço>/
├── domain/      entidades, status, erros de negócio (sem dependências externas)
├── usecase/     regras de aplicação + portas (interfaces) que elas consomem
└── adapter/     implementações das portas: httpapi, postgres, cache, consumer, ffmpeg, smtp...
cmd/<serviço>/main.go   composição (injeção de dependências) e ciclo de vida
pkg/                    código compartilhado: auth (JWT), httpx, messaging, storage, config, logger
```

A regra de dependência aponta sempre para dentro: `adapter → usecase → domain`. Os casos de uso dependem de interfaces, o que permite testá-los com fakes em memória, sem banco ou broker.

## 8. Modelo de dados

```mermaid
erDiagram
    USERS {
        uuid id PK
        varchar name
        varchar email UK
        varchar password_hash
        timestamptz created_at
    }
    VIDEOS {
        uuid id PK
        uuid user_id "ref. lógica a users"
        varchar original_filename
        varchar storage_key
        bigint size_bytes
        varchar status "PENDING|PROCESSING|DONE|FAILED"
        int frame_count
        varchar zip_key
        text error_message
        timestamptz created_at
        timestamptz updated_at
    }
    OUTBOX {
        bigserial id PK
        uuid aggregate_id
        varchar routing_key
        jsonb payload
        timestamptz created_at
        timestamptz published_at "NULL = pendente"
    }
    VIDEOS ||--o{ OUTBOX : "gera eventos"
```

Os scripts estão em [`db/init`](../db/init) e rodam automaticamente na primeira subida do Postgres. Cada serviço tem o seu banco e o seu usuário (**database-per-service**): `users` fica em `auth_db` e `videos`/`outbox` em `video_db`. Não existe FK entre serviços; a relação `videos.user_id` é lógica.

## 9. Escalabilidade

| Componente | Como escala |
|---|---|
| processor-worker | Horizontal: `docker compose up -d --scale processor-worker=5` (*validado: 20 uploads simultâneos aceitos em 3s e processados em 15s por 4 réplicas*). Também vertical com `WORKER_CONCURRENCY`. Todas as réplicas consomem a mesma fila (competing consumers). |
| video-service | Stateless (o upload vai em streaming para o MinIO). O relay usa `FOR UPDATE SKIP LOCKED`, então várias réplicas não duplicam publicação. |
| auth-service | Stateless (JWT). |
| Leitura de status | Cache Redis por usuário (TTL 30s, invalidado a cada mudança de status). |
| Kubernetes | HPA por CPU no video/auth (2 a 5 réplicas); **KEDA** escalando o worker de 1 a 5 réplicas pela fila `video.process`. |

### Kubernetes

O chart [`deploy/helm/fiapx`](../deploy/helm/fiapx) sobe os quatro serviços, a infraestrutura e a observabilidade. O script [`scripts/k8s.ps1`](../scripts/k8s.ps1) faz isso em um cluster local com kind.

```mermaid
flowchart LR
    user([Navegador]) --> gw[gateway<br/>nginx]
    gw --> auth[auth-service<br/>HPA 2..5]
    gw --> video[video-service<br/>HPA 2..5]
    auth --> pg[(PostgreSQL<br/>StatefulSet)]
    video --> pg & redis[(Redis)] & minio[(MinIO<br/>StatefulSet)]
    video <--> mq[[RabbitMQ<br/>StatefulSet]]
    mq <--> worker[processor-worker<br/>1..5]
    worker --> minio
    mq --> notif[notification-service] --> mail[Mailpit]
    keda{{KEDA}} -. tamanho de video.process .-> mq
    keda -. escala .-> worker
```

- **Escala pela fila, não por CPU.** O KEDA mantém uma réplica para cada 2 vídeos (o mesmo valor de `WORKER_CONCURRENCY`). A contagem inclui os vídeos em processamento, para não reduzir réplicas enquanto elas trabalham.
- **Reduzir réplicas não perde vídeo.** Ao receber o SIGTERM, o worker para de consumir e tem até 31 minutos para concluir o que está em andamento. Se for morto antes, a mensagem sem ack volta para a fila.
- **Memória previsível no upload.** O envio ao MinIO usa partes de 16 MiB. Sem definir esse tamanho, o cliente aloca cerca de 537 MiB por upload de tamanho desconhecido.
- **Sem cópias de configuração.** Os scripts de banco, o front-end e o dashboard viram ConfigMaps a partir dos mesmos arquivos usados pelo Compose.
- **Limites desta versão.** PostgreSQL, RabbitMQ e MinIO rodam com uma réplica cada, com volume persistente mas sem alta disponibilidade. Em produção seriam serviços gerenciados (RDS, Amazon MQ, S3).

## 10. Segurança

- Senhas com **bcrypt**; JWT HS256 com expiração e emissor validados.
- Todo acesso a vídeos é filtrado pelo dono: um vídeo de outro usuário responde `404`, sem revelar que existe.
- O download não expõe o bucket. O `video-service` faz streaming do objeto depois de checar o dono.
- Limite de tamanho de upload (`MAX_UPLOAD_MB`), validação de extensão e rate limit no login.
- Contêineres não-root (distroless/alpine), credenciais via variáveis de ambiente (`.env` no Compose; `Secret` gerado pelo chart a partir de `secrets.*` no Kubernetes). Postgres e RabbitMQ só são publicados em `127.0.0.1` no Compose.
- O HTML dos e-mails escapa os dados do usuário (sem injeção de HTML).

## 11. Observabilidade

- **Métricas** (Prometheus): `http_requests_total`, `http_request_duration_seconds`, `outbox_events_published_total`, `videos_processed_total{result}`, `video_processing_duration_seconds`, `video_processing_in_flight`, `notifications_sent_total` e as métricas por fila do RabbitMQ.
- **Dashboard** (Grafana, provisionado): fila aguardando/retry/DLQ, workers ativos, throughput, p50/p95 de processamento, latência HTTP e erros 5xx.
- **Logs** estruturados em JSON (`slog`) com `service`, `video_id` e `attempt`.

## 12. CI/CD

```mermaid
flowchart LR
    trigger([PR / push develop<br/>push main / tag v*])
    subgraph gates[Quality gates]
        lint[Lint e testes<br/>gofmt · go vet · govulncheck<br/>go test -race + Testcontainers<br/>cobertura ≥ 75%]
        sonar[SonarCloud<br/>quality gate]
        compose[Validar docker-compose<br/>dev + prod]
        k8s[Kubernetes<br/>helm lint + kind + teste ponta a ponta]
    end
    img[Imagem por serviço ×4<br/>build + Trivy<br/>CRITICAL com fix bloqueia]
    trigger --> lint & sonar & compose & k8s
    lint & sonar & compose & k8s --> img
    img -->|PR / develop| stop([só valida, sem publicar])
    img -->|push main| latest[GHCR: latest, sha-commit<br/>multi-arch amd64/arm64]
    img -->|tag vX.Y.Z| rel[GHCR: X.Y.Z, X.Y, sha-commit<br/>multi-arch amd64/arm64]
```

**Quality gates**: `Lint e testes`, `SonarCloud`, `Validar docker-compose` e `Imagem <serviço>` para os quatro serviços são checks obrigatórios nas branches protegidas. O job `Kubernetes (Helm + kind)` precisa passar para as imagens serem construídas. Os testes de integração usam Testcontainers com os mesmos scripts de `db/init` do Compose, então o schema testado é o que sobe em produção.

**Fluxo de branches.** `develop` integra as features (PRs com squash, 1 aprovação, aprovações descartadas a cada novo push); `main` recebe apenas PRs de release vindos da `develop`. A tag `vX.Y.Z` na `main` gera as imagens versionadas: `v0.1.0` é a primeira release e `v1.0.0` a entrega final.

**Registry: GHCR em vez do ECR** usado na fase anterior. O GitHub Container Registry autentica com o `GITHUB_TOKEN` do próprio workflow (nenhuma credencial externa para gerenciar), as imagens ficam públicas para os avaliadores baixarem sem login e o `docker-compose.prod.yml` sobe o ambiente direto delas. Migrar para o ECR muda apenas o passo de login e o prefixo das imagens.

**Exclusões de cobertura** (SonarCloud e gate de 75%): a cobertura mede todo o código Go (domínio, casos de uso, handlers, consumidores, repositórios, cache, worker e JWT). Ficam de fora apenas:

| Caminho | Motivo |
|---|---|
| `cmd/**` | Composition roots: só montam dependências e ciclo de vida, sem regra de negócio |
| `pkg/logger`, `pkg/config` | Configuração trivial de `slog` e leitura de variáveis de ambiente |
| `pkg/storage`, `pkg/postgres`, `pkg/messaging/rabbitmq.go` | Clientes finos sobre MinIO, pgxpool e RabbitMQ; validados ponta a ponta no Compose |
| `internal/testinfra` | Infraestrutura de teste (Testcontainers), não é código de produção |
| `web/` | Front-end estático de demonstração |

## 13. Decisões (ADRs resumidos)

| # | Decisão | Motivo | Alternativas |
|---|---|---|---|
| 1 | **Go** em todos os serviços | Continuidade com o protótipo, binários pequenos, concorrência nativa para workers | Java/Spring, .NET |
| 2 | **RabbitMQ** | Work queue com ack, DLX/TTL nativos para retry, painel de gestão simples | Kafka (melhor para streaming/replay, mais complexo para filas de trabalho) |
| 3 | **Transactional Outbox** | Evita dual-write (banco + broker) e garante que todo upload aceito vire evento | Publicar direto no handler (perde eventos se o broker falhar) |
| 4 | **MinIO (S3)** para arquivos | Workers e API sem disco compartilhado; troca transparente por AWS S3 | Volume compartilhado (não escala entre nós) |
| 5 | **Database-per-service** | Autonomia e baixo acoplamento entre auth e vídeo | Banco único compartilhado |
| 6 | **JWT stateless** | Qualquer réplica valida o token sem chamar o auth-service | Sessão em Redis, OAuth2/Keycloak (evolução) |
| 7 | **Reconexão automática** com o broker (`messaging.RunWithReconnect`, backoff até 30s) | A API HTTP não depende do RabbitMQ: com o broker fora, uploads continuam aceitos e os eventos aguardam no outbox | Crash-only (reiniciar o contêiner), que deixaria a API fora do ar junto com o broker |
| 8 | **Docker Compose** para desenvolvimento e **Kubernetes** (Helm) para escala | O Compose sobe tudo com um comando; o Kubernetes traz autoscaling e autorrecuperação | Só Compose (escala manual), manifests sem Helm |
| 9 | **GitHub Container Registry** (imagens públicas, multi-arch) | Sem credenciais externas (`GITHUB_TOKEN`), pull público para os avaliadores, integrado ao repositório | Amazon ECR (fase anterior; exige credenciais AWS e pull autenticado), Docker Hub |
| 10 | **Quality gate do SonarCloud** como check obrigatório | Barra bugs, vulnerabilidades, duplicação e queda de cobertura no código novo antes do merge | Apenas o gate de cobertura do `go test`, SonarQube self-hosted |
| 11 | **Testes de integração com Testcontainers** (PostgreSQL com `db/init` real, Redis) | Testa SQL, constraints e cache contra as versões reais, no CI e localmente, sem ambiente compartilhado | Mocks de banco (não pegam erro de SQL), banco de teste fixo |
| 12 | **Fluxo `develop` → `main`** com squash e branches protegidas | Histórico linear, `main` sempre entregável, release explícita por PR + tag `vX.Y.Z` | Trunk-based só com `main`, GitFlow completo (release/hotfix branches) |
| 13 | **KEDA** para escalar os workers | A fila mostra o trabalho pendente antes de a CPU subir | HPA por CPU (reage tarde e não enxerga a fila) |
