# Roteiro do vídeo (máximo 10 minutos)

> Deixe antes da gravação: `docker compose up -d --build` já rodando, abas abertas (aplicação, Mailpit, RabbitMQ, Grafana, GitHub Actions), um vídeo curto válido (~30s) e um arquivo `.mp4` corrompido (ex.: um `.txt` renomeado).

| Tempo | Bloco | O que mostrar / falar |
|---|---|---|
| 0:00–0:45 | **Problema** | O protótipo (`projeto-fiapx/main.go`): processamento síncrono dentro do request, disco local, sem auth, sem banco, sem testes. Ligar cada falha a um requisito do desafio. |
| 0:45–3:00 | **Arquitetura** | Diagrama de contêineres em `docs/arquitetura.md`: gateway, 4 microsserviços, RabbitMQ, Postgres, Redis, MinIO, Prometheus/Grafana. Explicar o fluxo (diagrama de sequência) e a máquina de estados. |
| 3:00–4:00 | **Não perder requisições** | Transactional Outbox, filas duráveis, publisher confirms, ack manual, retry com atraso, DLQ. Mostrar a topologia no painel do RabbitMQ. |
| 4:00–4:30 | **Código e qualidade** | Estrutura Clean Architecture (`domain/usecase/adapter`), um teste de caso de uso, pipeline do GitHub Actions verde (gofmt, vet, testes com race, cobertura ≥ 75%, build/push das imagens). Scripts SQL em `db/init`. |
| 4:30–7:00 | **Demo: fluxo feliz** | Criar conta → login → enviar **2 ou 3 vídeos de uma vez** → status PENDING → PROCESSING → DONE na lista → baixar o zip e abrir os frames → e-mail de sucesso no Mailpit. |
| 7:00–8:00 | **Demo: erro** | Enviar o arquivo corrompido → status FAILED com a mensagem → e-mail de falha no Mailpit. |
| 8:00–9:30 | **Demo: pico e escala** | `./scripts/pico.ps1 -Video <arquivo> -Quantidade 20`: todos os uploads aceitos (202). No Grafana, a fila sobe. `docker compose up -d --scale processor-worker=5`: workers ativos sobem e a fila drena mais rápido. Opcional: `docker compose stop rabbitmq` durante uploads, mostrar que continuam aceitos (outbox), religar e ver os eventos publicados. |
| 9:30–10:00 | **Fechamento** | Requisitos atendidos (tabela do README) e próximos passos: Kubernetes + KEDA, S3 real, OAuth2/Keycloak, testes de integração com Testcontainers, tracing com OpenTelemetry. |
