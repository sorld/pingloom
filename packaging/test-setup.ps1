# Проверяем реальную установку в одноразовом профиле. На компьютере разработчика тест не запускаем.
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or -not $IsWindows) {
    throw 'Тест выполняется только на временной машине Windows в GitHub Actions'
}
$version = (Get-Item .\dist\Pingloom.exe).VersionInfo.ProductVersion
$setup = (Resolve-Path ".\dist\Pingloom-$version-Setup-x64.exe").Path
$folder = Join-Path $env:RUNNER_TEMP 'Проверка установки\Pingloom'
$binary = Join-Path $folder 'Pingloom.exe'
$desktop = Join-Path ([Environment]::GetFolderPath('DesktopDirectory')) 'Pingloom.lnk'
$menu = Join-Path ([Environment]::GetFolderPath('Programs')) 'Pingloom.lnk'
$registry = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\sorld.Pingloom_is1'
$marker = Join-Path $folder 'test.csv'
function Start-PingloomSetup([string]$Path, [string]$Options) {
    $proc = Start-Process -FilePath $Path -ArgumentList "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- $Options" -Wait -PassThru
    if ($proc.ExitCode -ne 0) { throw "Сбой запуска $Path, код $($proc.ExitCode)" }
}
foreach ($item in $folder, $desktop, $menu, $registry) {
    if (Test-Path $item) { throw "Тест требует чистого профиля, найден $item" }
}
Start-PingloomSetup $setup "/DIR=""$folder"" /TASKS=""!desktopicon"""
if ((Test-Path $desktop) -or !(Test-Path $menu)) { throw 'Не соблюден выбор ярлыков' }
if ((Get-FileHash $binary).Hash -ne (Get-FileHash .\dist\Pingloom.exe).Hash) { throw 'Содержимое EXE отличается' }
if (Get-Process Pingloom -ErrorAction SilentlyContinue) { throw 'Тихая установка запустила приложение' }
Write-Host 'Установка и проверка установленного файла прошли успешно'
Set-Content $marker 'keep'
Start-PingloomSetup $setup '/TASKS="desktopicon"'
$entry = Get-ItemProperty $registry
if ($entry.DisplayVersion -ne $version -or $entry.InstallLocation.TrimEnd('\') -ne $folder) {
    throw 'При переустановке потеряна папка или версия'
}
# Путь с кириллицей читаем через Unicode-интерфейс проводника Windows.
$shell = New-Object -ComObject Shell.Application
foreach ($shortcut in $menu, $desktop) {
    if (!(Test-Path -LiteralPath $shortcut)) { throw "Нет ярлыка $shortcut" }
    $parent = $shell.NameSpace([string][IO.Path]::GetDirectoryName($shortcut))
    $item = $parent.ParseName([IO.Path]::GetFileName($shortcut))
    $target = [Environment]::ExpandEnvironmentVariables([string]$item.GetLink.Path)
    Write-Host "Ярлык $shortcut открывает $target"
    if (-not $target -or !(Test-Path -LiteralPath $target -PathType Leaf)) {
        throw "Ярлык должен открывать $binary"
    }
    if ((Get-Item -LiteralPath $target).FullName -ne (Get-Item -LiteralPath $binary).FullName) {
        throw "Ожидался файл $binary, получен $target"
    }
}
Write-Host 'Переустановка, версия и два ярлыка проверены'
$uninstall = $entry.UninstallString.Trim('"')
if ([IO.Path]::GetDirectoryName($uninstall) -ne $folder) { throw 'Неожиданный путь удаления' }
Start-PingloomSetup $uninstall ''
foreach ($item in $binary, $menu, $desktop, $uninstall, $registry, (Join-Path $folder 'QUICKSTART.txt')) {
    if (Test-Path $item) { throw "После удаления остался $item" }
}
if ((Get-Content $marker) -ne 'keep') { throw 'Удаление затронуло чужой файл' }
Write-Host 'Удаление проверено, пользовательский CSV сохранен'
