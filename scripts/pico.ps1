<#
.SYNOPSIS
  Simula um pico: envia o mesmo vídeo N vezes em paralelo e acompanha o status até todos terminarem.

.EXAMPLE
  ./scripts/pico.ps1 -Video C:\videos\aula.mp4 -Quantidade 20
#>
param(
  [Parameter(Mandatory)] [string] $Video,
  [int] $Quantidade = 10,
  [string] $BaseUrl = "http://localhost:8080/api",
  [string] $Email = "pico@fiapx.com",
  [string] $Senha = "senha1234"
)

$ErrorActionPreference = "Stop"
if (-not (Test-Path $Video)) { throw "Arquivo não encontrado: $Video" }

# Cadastro (ignora se já existir) e login
try {
  Invoke-RestMethod -Method Post -Uri "$BaseUrl/auth/register" -ContentType "application/json" `
    -Body (@{ name = "Teste de Pico"; email = $Email; password = $Senha } | ConvertTo-Json) | Out-Null
} catch { }
$login = Invoke-RestMethod -Method Post -Uri "$BaseUrl/auth/login" -ContentType "application/json" `
  -Body (@{ email = $Email; password = $Senha } | ConvertTo-Json)
$token = $login.access_token
Write-Host "Autenticado como $Email" -ForegroundColor Green

# Envio paralelo (curl.exe já vem no Windows 10+)
Write-Host "Enviando $Quantidade uploads em paralelo..." -ForegroundColor Cyan
$inicio = Get-Date
$jobs = 1..$Quantidade | ForEach-Object {
  Start-Job -ArgumentList $BaseUrl, $token, $Video -ScriptBlock {
    param($url, $tk, $file)
    curl.exe -s -o NUL -w "%{http_code}" -H "Authorization: Bearer $tk" -F "video=@$file" "$url/videos"
  }
}
$codigos = $jobs | Wait-Job | Receive-Job
$jobs | Remove-Job
$aceitos = ($codigos | Where-Object { $_ -eq "202" }).Count
Write-Host ("{0}/{1} uploads aceitos (202) em {2:N1}s" -f $aceitos, $Quantidade, ((Get-Date) - $inicio).TotalSeconds) -ForegroundColor Green

# Acompanha o processamento
$headers = @{ Authorization = "Bearer $token" }
do {
  Start-Sleep -Seconds 3
  $videos = (Invoke-RestMethod -Uri "$BaseUrl/videos" -Headers $headers).videos
  $porStatus = $videos | Group-Object status | ForEach-Object { "$($_.Name)=$($_.Count)" }
  Write-Host ("[{0:HH:mm:ss}] {1}" -f (Get-Date), ($porStatus -join "  "))
} while ($videos | Where-Object { $_.status -in @("PENDING", "PROCESSING") })

Write-Host ("Concluído em {0:N1}s" -f ((Get-Date) - $inicio).TotalSeconds) -ForegroundColor Green
