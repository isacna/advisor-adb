<#
.SYNOPSIS
  Confere (e, se você deixar, instala) o que o ponte-adb.exe precisa no PC com o Android Studio.

.DESCRIPTION
  Rode no PowerShell, na pasta onde salvou este arquivo:

    powershell -ExecutionPolicy Bypass -File .\requisitos-pc.ps1

  Antes de instalar qualquer coisa, o script pergunta. Opções:
    -Sim        instala o que faltar sem perguntar
    -Servidor   host:porta do servidor para testar a rede (padrão: o do código já salvo)
    -Pasta      onde fica o ponte-adb.exe (padrão: Documentos)
    -Dev        confere também o que é preciso para desenvolver a ponte (Go e git)
#>
param(
    [switch]$Sim,
    [switch]$Dev,
    [string]$Servidor = "",
    [string]$Pasta = [Environment]::GetFolderPath("MyDocuments")
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$Repo = "isacna/advisor-adb"
$GoMinimo = [version]"1.25"
$resultado = New-Object System.Collections.Generic.List[object]

function Anotar($item, $estado, $detalhe) {
    $resultado.Add([pscustomobject]@{ Item = $item; Estado = $estado; Detalhe = $detalhe })
    $cor = @{ "OK" = "Green"; "FALTA" = "Red"; "AVISO" = "Yellow" }[$estado]
    Write-Host ("[{0,-5}] {1}: {2}" -f $estado, $item, $detalhe) -ForegroundColor $cor
}

# Marca como resolvido o último item anotado, depois de uma instalação que deu certo.
function Resolvido { $resultado[$resultado.Count - 1].Estado = "OK"; Write-Host "   Resolvido." -ForegroundColor Green }

function Confirmar($pergunta) {
    if ($Sim) { return $true }
    if ([Console]::IsInputRedirected) { return $false }  # sem ninguém para responder: não instala
    $r = Read-Host "$pergunta [s/N]"
    return $r -match '^(s|sim|y|yes)$'
}

function Tem-Winget { return [bool](Get-Command winget -ErrorAction SilentlyContinue) }

function Instalar-Winget($id) {
    winget install --id $id -e --silent --accept-source-agreements --accept-package-agreements
    if ($LASTEXITCODE -ne 0) { throw "winget terminou com código $LASTEXITCODE" }
}

function Pasta-SDK {
    foreach ($d in @($env:ANDROID_HOME, $env:ANDROID_SDK_ROOT, (Join-Path $env:LOCALAPPDATA "Android\Sdk"))) {
        if ($d -and (Test-Path $d)) { return $d }
    }
    return $null
}

function Achar-SdkManager($sdk) {
    if (-not $sdk) { return $null }
    $c = Get-ChildItem (Join-Path $sdk "cmdline-tools") -Filter sdkmanager.bat -Recurse -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($c) { return $c.FullName }
    return $null
}

function Instalar-PacoteSDK($sdk, $pacote) {
    $sm = Achar-SdkManager $sdk
    if (-not $sm) { return $false }
    & $sm --install $pacote | Out-Host
    return $LASTEXITCODE -eq 0
}

function Baixar-Verificado($url, $destino, $sha256) {
    Invoke-WebRequest -Uri $url -OutFile $destino -UseBasicParsing
    $h = (Get-FileHash $destino -Algorithm SHA256).Hash.ToLower()
    if ($h -ne $sha256.ToLower()) {
        Remove-Item $destino -Force
        throw "o arquivo baixado de $url não confere (SHA-256 diferente)"
    }
}

Write-Host "`n== Ponte ADB: conferindo o computador ==`n"

# 1. Android SDK e adb
$sdk = Pasta-SDK
$adb = $null
if ($sdk -and (Test-Path (Join-Path $sdk "platform-tools\adb.exe"))) { $adb = Join-Path $sdk "platform-tools\adb.exe" }
elseif (Get-Command adb.exe -ErrorAction SilentlyContinue) { $adb = (Get-Command adb.exe).Source }

if (-not $sdk -and -not $adb) {
    Anotar "Android Studio" "FALTA" "não achei o Android SDK"
    if ((Tem-Winget) -and (Confirmar "Instalar o Android Studio pelo winget?")) {
        try {
            Instalar-Winget "Google.AndroidStudio"
            Write-Host "   Abra o Android Studio uma vez e conclua o assistente: ele baixa o SDK. Depois rode este script de novo."
        } catch { Write-Host "   Não deu certo: $_" }
    }
}

if ($adb) {
    $v = (& $adb version 2>$null | Select-String "^Version ").ToString() -replace "^Version ", ""
    Anotar "adb (Platform-Tools)" "OK" "$adb ($v)"
} else {
    Anotar "adb (Platform-Tools)" "FALTA" "Android Studio > Settings > Android SDK > SDK Tools > Android SDK Platform-Tools"
    if (Confirmar "Instalar o Android SDK Platform-Tools?") {
        try {
            if (-not (Instalar-PacoteSDK $sdk "platform-tools")) {
                if (-not (Tem-Winget)) { throw "sem sdkmanager e sem winget" }
                Instalar-Winget "Google.PlatformTools"
            }
            Write-Host "   Instalado. Feche e abra o PowerShell e rode este script de novo."
        } catch { Write-Host "   Não deu certo: $_" }
    }
}

# 2. Emulador e AVDs (só para o agente ligar emuladores; celular no USB dispensa)
$emu = if ($sdk) { Join-Path $sdk "emulator\emulator.exe" } else { $null }
if ($emu -and (Test-Path $emu)) {
    Anotar "Emulador" "OK" $emu
    $avds = @(& $emu -list-avds 2>$null | Where-Object { $_ -match '^[A-Za-z0-9._-]+$' })
    if ($avds.Count -gt 0) {
        Anotar "Aparelhos virtuais (AVD)" "OK" ($avds -join ", ")
    } else {
        Anotar "Aparelhos virtuais (AVD)" "AVISO" "nenhum. Crie um no Android Studio: Device Manager > Create Virtual Device"
    }
} else {
    Anotar "Emulador" "AVISO" "não instalado (dispensável se usar celular no USB). Android Studio > SDK Tools > Android Emulator"
    if ($sdk -and (Achar-SdkManager $sdk) -and (Confirmar "Instalar o Android Emulator?")) {
        if (Instalar-PacoteSDK $sdk "emulator") { Write-Host "   Instalado." } else { Write-Host "   Não deu certo." }
    }
}

# 3. ponte-adb.exe
$exe = Join-Path $Pasta "ponte-adb.exe"
if (Test-Path $exe) {
    Anotar "ponte-adb.exe" "OK" $exe
} else {
    Anotar "ponte-adb.exe" "FALTA" "não está em $Pasta"
    if (Confirmar "Baixar a versão mais recente do ponte-adb.exe para $Pasta?") {
        try {
            $base = "https://github.com/$Repo/releases/latest/download"
            # baixa para arquivo: o GitHub serve como binário e o .Content viria em bytes
            $arqSomas = Join-Path $env:TEMP "ponte-adb-SHA256SUMS.txt"
            Invoke-WebRequest -Uri "$base/SHA256SUMS.txt" -OutFile $arqSomas -UseBasicParsing
            $somas = Get-Content $arqSomas -Raw
            Remove-Item $arqSomas -Force
            $linha = ($somas -split "`n") | Where-Object { $_ -match '\s\*?ponte-adb\.exe\s*$' } | Select-Object -First 1
            if (-not $linha) { throw "SHA256SUMS.txt da release não tem o ponte-adb.exe" }
            Baixar-Verificado "$base/ponte-adb.exe" $exe (($linha -split '\s+')[0])
            Write-Host "   Baixado e conferido: $exe"
            Resolvido
        } catch { Write-Host "   Não deu certo: $_" }
    }
}

# 4. Rede até o servidor
if (-not $Servidor) {
    $cfg = Join-Path ([Environment]::GetFolderPath("ApplicationData")) "ponte-adb\config.json"
    if (Test-Path $cfg) {
        try {
            $codigo = ((Get-Content $cfg -Raw | ConvertFrom-Json).codigo) -replace '^PONTE-', ''
            $b64 = $codigo.Replace('-', '+').Replace('_', '/')
            $b64 += "=" * ((4 - $b64.Length % 4) % 4)
            $Servidor = ([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($b64)) | ConvertFrom-Json).h
        } catch { }
    }
}
if ($Servidor) {
    $partes = $Servidor -split ":"
    $alvo, $porta = $partes[0], [int]$partes[-1]
    $ok = (Test-NetConnection $alvo -Port $porta -WarningAction SilentlyContinue).TcpTestSucceeded
    if ($ok) { Anotar "Rede até o servidor" "OK" "$alvo porta $porta" }
    else { Anotar "Rede até o servidor" "FALTA" "$alvo porta $porta não responde: confira a VPN ou avise quem administra o servidor" }
} else {
    Anotar "Rede até o servidor" "AVISO" "sem código salvo; para testar: -Servidor host:porta"
}

# 5. Desenvolvimento (opcional)
if ($Dev) {
    $go = Get-Command go -ErrorAction SilentlyContinue
    $versaoGo = $null
    if ($go) { if ((& go version) -match 'go(\d+\.\d+(\.\d+)?)') { $versaoGo = [version]$Matches[1] } }
    if ($versaoGo -and $versaoGo -ge $GoMinimo) {
        Anotar "Go" "OK" "$versaoGo"
    } else {
        Anotar "Go" "FALTA" "precisa de Go $GoMinimo ou mais novo"
        if (Confirmar "Instalar o Go mais recente em $env:LOCALAPPDATA\Programs\go (sem precisar de administrador)?") {
            try {
                $rel = (Invoke-RestMethod "https://go.dev/dl/?mode=json") | Where-Object { $_.stable } | Select-Object -First 1
                $arq = $rel.files | Where-Object { $_.os -eq "windows" -and $_.arch -eq "amd64" -and $_.kind -eq "archive" } | Select-Object -First 1
                $zip = Join-Path $env:TEMP $arq.filename
                Baixar-Verificado "https://go.dev/dl/$($arq.filename)" $zip $arq.sha256
                $programas = Join-Path $env:LOCALAPPDATA "Programs"
                New-Item -ItemType Directory -Force $programas | Out-Null
                if (Test-Path "$programas\go") { Remove-Item -Recurse -Force "$programas\go" }
                Expand-Archive $zip -DestinationPath $programas
                Remove-Item $zip -Force
                $bin = "$programas\go\bin"
                $pathUsuario = [Environment]::GetEnvironmentVariable("Path", "User")
                if (($pathUsuario -split ";") -notcontains $bin) {
                    [Environment]::SetEnvironmentVariable("Path", ($pathUsuario.TrimEnd(";") + ";" + $bin), "User")
                }
                $env:Path += ";$bin"
                Write-Host "   Instalado: $(& "$bin\go.exe" version). Abra um PowerShell novo para usar."
                if ((& "$bin\go.exe" version) -match 'go(\d+\.\d+)' -and [version]$Matches[1] -ge $GoMinimo) { Resolvido }
            } catch { Write-Host "   Não deu certo: $_" }
        }
    }
    if (Get-Command git -ErrorAction SilentlyContinue) { Anotar "git" "OK" (git --version) }
    else {
        Anotar "git" "FALTA" "necessário para desenvolver"
        if ((Tem-Winget) -and (Confirmar "Instalar o git pelo winget?")) {
            try { Instalar-Winget "Git.Git" } catch { Write-Host "   Não deu certo: $_" }
        }
    }
}

$faltas = @($resultado | Where-Object { $_.Estado -eq "FALTA" })
Write-Host ""
if ($faltas.Count -eq 0) {
    Write-Host "Tudo certo. Dê dois cliques no ponte-adb.exe." -ForegroundColor Green
    exit 0
}
Write-Host "Ainda falta: $(($faltas | ForEach-Object { $_.Item }) -join ', '). Se algo foi instalado agora, rode o script de novo." -ForegroundColor Red
exit 1
