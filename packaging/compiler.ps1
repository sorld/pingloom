# Устанавливаем компилятор только на одноразовую машину GitHub Actions.
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or -not $IsWindows) {
    throw 'Этот сценарий предназначен для временной машины Windows в GitHub Actions'
}
$installer = Join-Path $env:RUNNER_TEMP 'innosetup-7.1.1-x64.exe'
$folder = Join-Path $env:RUNNER_TEMP 'Inno7'
$uri = 'https://github.com/jrsoftware/issrc/releases/download/is-7_1_1/innosetup-7.1.1-x64.exe'
Invoke-WebRequest -Uri $uri -OutFile $installer -MaximumRetryCount 3
if ((Get-FileHash $installer -Algorithm SHA256).Hash -ne '8a5a6711c3766a6e5fb74f280ba0e3551e719ce94538d901fdbd1f8f9920b3f0') {
    throw 'Контрольная сумма Inno Setup не совпадает'
}
$proc = Start-Process $installer -ArgumentList "/SP- /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /CURRENTUSER /DIR=""$folder""" -Wait -PassThru
if ($proc.ExitCode -ne 0) { throw "Inno Setup завершился с кодом $($proc.ExitCode)" }
$compiler = Join-Path $folder 'ISCC.exe'
if (-not (Test-Path $compiler)) { throw 'Компилятор не найден' }
"ISCC=$compiler" >> $env:GITHUB_ENV
