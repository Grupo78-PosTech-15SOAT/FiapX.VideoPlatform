<#
.SYNOPSIS
  Sobe (ou remove) a plataforma em um cluster Kubernetes local com kind, KEDA e Helm.

.DESCRIPTION
  Requer Docker, kind, kubectl e helm no PATH. Pode ser executado de novo para atualizar o ambiente.
  Usa as mesmas portas do docker-compose: derrube o Compose antes.

.EXAMPLE
  ./scripts/k8s.ps1                  # usa as imagens publicadas no GHCR (latest)
  ./scripts/k8s.ps1 -Tag 1.0.0       # usa uma release
  ./scripts/k8s.ps1 -Build           # constroi as imagens a partir do codigo local
  ./scripts/k8s.ps1 -Remover         # apaga o cluster
#>
param(
  [string] $Tag = "latest",
  [switch] $Build,
  [switch] $Remover
)

$ErrorActionPreference = "Stop"
$raiz = Split-Path $PSScriptRoot -Parent
$cluster = "fiapx"
$ns = "fiapx"
$contexto = "kind-$cluster"
$kedaVersao = "2.21.2"
$metricsServerVersao = "3.14.0" # versao do chart

# Comandos nativos nao geram excecao no PowerShell 5.1: confere o codigo de saida.
function Assert-Ok([string] $Etapa) { if ($LASTEXITCODE -ne 0) { throw "Falha em: $Etapa" } }
function Write-Etapa([string] $Texto) { Write-Host "==> $Texto" -ForegroundColor Cyan }

foreach ($cmd in "docker", "kind", "kubectl", "helm") {
  if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) { throw "Comando nao encontrado: $cmd" }
}

if ($Remover) {
  kind delete cluster --name $cluster
  Assert-Ok "remover cluster"
  return
}

Push-Location $raiz
try {
  $clusters = @(kind get clusters)
  Assert-Ok "listar clusters"
  if ($clusters -notcontains $cluster) {
    Write-Etapa "Criando cluster kind"
    kind create cluster --config deploy/k8s/kind-config.yaml --wait 120s
    Assert-Ok "criar cluster"
  }

  $registry = "ghcr.io/grupo78-postech-15soat"
  if ($Build) {
    $registry = "fiapx.local"
    # Tag nova a cada build, para o Kubernetes trocar os pods.
    $Tag = Get-Date -Format "yyyyMMddHHmmss"
    foreach ($svc in "auth-service", "video-service", "processor-worker", "notification-service") {
      Write-Etapa "Construindo $svc"
      $alvo = if ($svc -eq "processor-worker") { "worker-runtime" } else { "runtime" }
      $imagem = "$registry/fiapx-${svc}:$Tag"
      docker build --provenance=false --build-arg "SERVICE=$svc" --target $alvo -t $imagem .
      Assert-Ok "build de $svc"
      kind load docker-image $imagem --name $cluster
      Assert-Ok "carregar imagem de $svc"
    }
  }

  Write-Etapa "Instalando metrics-server (metricas de CPU para o HPA)"
  helm upgrade --install metrics-server metrics-server --repo https://kubernetes-sigs.github.io/metrics-server/ --version $metricsServerVersao `
    --kube-context $contexto --namespace kube-system --set "args={--kubelet-insecure-tls}"
  Assert-Ok "instalar metrics-server"

  Write-Etapa "Instalando KEDA $kedaVersao"
  helm upgrade --install keda keda --repo https://kedacore.github.io/charts --version $kedaVersao `
    --kube-context $contexto --namespace keda --create-namespace --wait --timeout 5m
  Assert-Ok "instalar KEDA"

  # Arquivos compartilhados com o Compose: o repositorio e a unica fonte, sem copias dentro do chart.
  Write-Etapa "Publicando ConfigMaps"
  if (-not (kubectl --context $contexto get namespace $ns --ignore-not-found -o name)) {
    kubectl --context $contexto create namespace $ns
    Assert-Ok "criar namespace"
  }
  $configMaps = [ordered]@{
    "fiapx-db-init"             = "db/init"
    "fiapx-web"                 = "web"
    "fiapx-grafana-datasources" = "deploy/grafana/provisioning/datasources"
    "fiapx-grafana-providers"   = "deploy/grafana/provisioning/dashboards"
    "fiapx-grafana-dashboards"  = "deploy/grafana/dashboards"
  }
  $hashes = @()
  foreach ($nome in $configMaps.Keys) {
    $pasta = $configMaps[$nome]
    kubectl --context $contexto -n $ns delete configmap $nome --ignore-not-found | Out-Null
    kubectl --context $contexto -n $ns create configmap $nome "--from-file=$pasta"
    Assert-Ok "criar ConfigMap $nome"
    $hashes += Get-ChildItem $pasta -File | Sort-Object Name | ForEach-Object { (Get-FileHash $_.FullName -Algorithm SHA256).Hash.Substring(0, 8) }
  }

  Write-Etapa "Instalando a plataforma (imagens: $registry, tag $Tag)"
  helm upgrade --install fiapx deploy/helm/fiapx --kube-context $contexto --namespace $ns `
    -f deploy/helm/fiapx/values-local.yaml `
    --set "image.registry=$registry" --set-string "image.tag=$Tag" `
    --set-string "configChecksum=$($hashes -join '-')" `
    --wait --timeout 10m
  if ($LASTEXITCODE -ne 0) {
    kubectl --context $contexto -n $ns get pods
    throw "Falha em: instalar a plataforma"
  }

  kubectl --context $contexto -n $ns get pods
  Write-Host ""
  Write-Host "Aplicacao: http://localhost:8080" -ForegroundColor Green
  Write-Host "Mailpit:   http://localhost:8025"
  Write-Host "RabbitMQ:  http://localhost:15672"
  Write-Host "Grafana:   http://localhost:3000"
  Write-Host "Escala:    kubectl --context $contexto -n $ns get hpa,pods -w"
} finally {
  Pop-Location
}
