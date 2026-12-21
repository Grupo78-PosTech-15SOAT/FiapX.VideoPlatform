#!/usr/bin/env bash
# Teste ponta a ponta contra um ambiente no ar (Compose ou Kubernetes):
# cadastro -> login -> upload -> DONE -> download do zip, e vídeo inválido -> FAILED -> e-mail.
# Requer curl, jq, unzip e ffmpeg.
set -euo pipefail

base="${BASE_URL:-http://localhost:8080}/api"
mailpit="${MAILPIT_URL:-http://localhost:8025}"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
email="smoke-$(date +%s)@fiapx.com"
senha="senha1234"

falhar() { echo "ERRO: $*" >&2; exit 1; }

ffmpeg -loglevel error -f lavfi -i testsrc=duration=3:size=320x240:rate=10 -pix_fmt yuv420p "$tmp/ok.mp4"
echo "isto não é um vídeo" > "$tmp/invalido.mp4"

echo "1. Cadastro e login"
curl -fsS -o /dev/null -H 'Content-Type: application/json' "$base/auth/register" \
  -d "{\"name\":\"Smoke\",\"email\":\"$email\",\"password\":\"$senha\"}"
token=$(curl -fsS -H 'Content-Type: application/json' "$base/auth/login" \
  -d "{\"email\":\"$email\",\"password\":\"$senha\"}" | jq -er .access_token)
auth="Authorization: Bearer $token"

echo "2. Sem token a API responde 401"
code=$(curl -s -o /dev/null -w '%{http_code}' "$base/videos")
[[ "$code" == 401 ]] || falhar "esperado 401, veio $code"

echo "3. Upload de um vídeo válido e um inválido"
curl -fsS -H "$auth" -F "video=@$tmp/ok.mp4" -F "video=@$tmp/invalido.mp4" "$base/videos" > "$tmp/upload.json"
ok=$(jq -er '.videos[] | select(.filename == "ok.mp4").id' "$tmp/upload.json")
invalido=$(jq -er '.videos[] | select(.filename == "invalido.mp4").id' "$tmp/upload.json")

aguardar() { # id status-esperado
  local id="$1" esperado="$2" status=""
  for _ in $(seq 60); do
    status=$(curl -fsS -H "$auth" "$base/videos/$id" | jq -r .status)
    [[ "$status" == "$esperado" ]] && return 0
    case "$status" in
      DONE | FAILED) break ;;
      *) sleep 2 ;;
    esac
  done
  falhar "vídeo $id: esperado $esperado, veio $status"
}

echo "4. Processamento"
aguardar "$ok" DONE
aguardar "$invalido" FAILED

echo "5. Download do zip"
curl -fsS -H "$auth" -o "$tmp/frames.zip" "$base/videos/$ok/download"
unzip -tq "$tmp/frames.zip"

echo "6. E-mail de falha"
for _ in $(seq 15); do
  if curl -fsS "$mailpit/api/v1/messages?limit=200" |
    jq -e --arg e "$email" '[.messages[] | select(any(.To[]; .Address == $e))] | length >= 2' > /dev/null; then
    echo "OK: fluxo completo validado"
    exit 0
  fi
  sleep 2
done
falhar "e-mails de sucesso e falha não chegaram ao Mailpit"
