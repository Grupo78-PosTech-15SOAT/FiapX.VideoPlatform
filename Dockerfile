# syntax=docker/dockerfile:1
# Dockerfile único (multi-stage) para todos os serviços Go.
#   docker build --build-arg SERVICE=auth-service --target runtime .
#   docker build --build-arg SERVICE=processor-worker --target worker-runtime .

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
ARG SERVICE
RUN test -n "$SERVICE" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/${SERVICE}

# Serviços HTTP/consumidores: imagem mínima, sem shell, usuário não-root.
FROM gcr.io/distroless/static-debian12:nonroot AS runtime
COPY --from=build /out/app /app
USER nonroot:nonroot
ENTRYPOINT ["/app"]

# Worker: precisa do ffmpeg.
FROM alpine:3.22 AS worker-runtime
RUN apk add --no-cache ffmpeg ca-certificates \
    && adduser -D -H -u 10001 app \
    && mkdir -p /work && chown app /work
COPY --from=build /out/app /app
USER app
ENV WORK_DIR=/work
ENTRYPOINT ["/app"]
