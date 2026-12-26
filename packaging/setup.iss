; Сохраняем один AppId для всех версий, чтобы обновления заменяли приложение.
#define AppVersion GetStringFileInfo("..\dist\Pingloom.exe", "ProductVersion")
#define ProjectUrl "https://github.com/sorld/pingloom"

[Setup]
AppId=sorld.Pingloom
AppName=Pingloom
AppVersion={#AppVersion}
AppPublisher=sorld
AppPublisherURL={#ProjectUrl}
AppSupportURL={#ProjectUrl}/issues
AppUpdatesURL={#ProjectUrl}/releases/latest
VersionInfoCompany=sorld
VersionInfoDescription=Установка Pingloom
VersionInfoProductName=Pingloom
VersionInfoVersion={#AppVersion}.0
VersionInfoProductVersion={#AppVersion}.0
SetupArchitecture=x64
MinVersion=10.0
PrivilegesRequired=lowest
DefaultDirName={localappdata}\Programs\Pingloom
DisableDirPage=no
DisableProgramGroupPage=yes
DisableWelcomePage=yes
DisableReadyPage=yes
UsePreviousAppDir=yes
UsePreviousTasks=yes
RestartApplications=no
UninstallDisplayIcon={app}\Pingloom.exe
UninstallDisplayName=Pingloom
SetupIconFile=pingloom.ico
WizardStyle=modern dynamic windows11
WizardSmallImageFile=mark.png
WizardImageFile=wizard.png
Compression=lzma2/max
SolidCompression=yes
OutputDir=..\dist
OutputBaseFilename=Pingloom-{#AppVersion}-Setup-x64

[Languages]
Name: "ru"; MessagesFile: "compiler:Languages\Russian.isl"

[Messages]
WizardSelectDir=Установка Pingloom
SelectDirDesc=Папка приложения
SelectDirLabel3=Pingloom будет доступен для текущего пользователя.
SelectDirBrowseLabel=Оставь предложенный путь или выбери другую папку.
WizardSelectTasks=Ярлыки
SelectTasksDesc=Ярлык в меню "Пуск" будет создан автоматически.
SelectTasksLabel2=Выбери, где еще разместить ярлык Pingloom.
FinishedHeadingLabel=Pingloom установлен
FinishedLabel=Открой Pingloom, чтобы начать замер. Для подключения игрового сервера понадобится его IPv4.
DirExists=Папка %1 уже существует. Установить Pingloom в эту папку?

[Tasks]
Name: "desktopicon"; Description: "Создать ярлык на рабочем столе"; Flags: unchecked

[Files]
Source: "..\dist\Pingloom.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\QUICKSTART.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\Pingloom"; Filename: "{app}\Pingloom.exe"; WorkingDir: "{app}"
Name: "{userdesktop}\Pingloom"; Filename: "{app}\Pingloom.exe"; WorkingDir: "{app}"; Tasks: desktopicon

[Run]
Filename: "{app}\Pingloom.exe"; WorkingDir: "{app}"; Description: "Запустить Pingloom"; Flags: nowait postinstall skipifsilent
