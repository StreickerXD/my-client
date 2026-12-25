; Setup für MY Client – pro Benutzer, ohne Adminrechte, Ordner wählbar.
; Gebaut im GitHub-Workflow: ISCC /DMyVersion=0.2.8 /DSourceExe=..\MY-Client.exe installer\my-client.iss
#ifndef MyVersion
  #define MyVersion "0.0.0"
#endif
#ifndef SourceExe
  #define SourceExe "..\MY-Client.exe"
#endif

[Setup]
AppId={{6B2F7C0E-3D4A-4E55-9A1B-5C8E2D1F4A77}
AppName=MY Client
AppVersion={#MyVersion}
AppPublisher=MY Client
DefaultDirName={localappdata}\Programs\MY Client
UsePreviousAppDir=yes
DisableProgramGroupPage=yes
DefaultGroupName=MY Client
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
OutputBaseFilename=MY-Client-Setup
OutputDir=..\out
SetupIconFile=icon.ico
UninstallDisplayIcon={app}\MY-Client.exe
UninstallDisplayName=MY Client
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=yes
RestartApplications=no
ShowLanguageDialog=no
LanguageDetectionMethod=none

[Languages]
Name: "german"; MessagesFile: "compiler:Languages\German.isl"

[Tasks]
Name: "desktopicon"; Description: "Verknüpfung auf dem Desktop erstellen"; GroupDescription: "Verknüpfungen:"

[Files]
Source: "{#SourceExe}"; DestDir: "{app}"; DestName: "MY-Client.exe"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\MY Client"; Filename: "{app}\MY-Client.exe"
Name: "{autodesktop}\MY Client"; Filename: "{app}\MY-Client.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\MY-Client.exe"; Description: "MY Client starten"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
; Reste des Selbst-Updates. Daten (%APPDATA%\HC-Client) und der Ordner "hintergruende" bleiben immer erhalten.
Type: files; Name: "{app}\MY-Client.exe.old"
Type: files; Name: "{app}\MY-Client.exe.new"

[Code]
function WebView2Installed: Boolean;
var v: String;
begin
  Result := False;
  if RegQueryStringValue(HKLM, 'SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', v) then Result := (v <> '') and (v <> '0.0.0.0');
  if not Result then
    if RegQueryStringValue(HKCU, 'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', v) then Result := (v <> '') and (v <> '0.0.0.0');
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var rc: Integer;
begin
  // Läuft MY Client noch, wird er beendet, damit die exe ersetzt werden kann (Daten bleiben unberührt).
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM MY-Client.exe', '', SW_HIDE, ewWaitUntilTerminated, rc);
  Sleep(800);
  Result := '';
end;

procedure CurStepChanged(CurStep: TSetupStep);
var rc: Integer;
begin
  if (CurStep = ssPostInstall) and (not WebView2Installed) then
  begin
    // Fehlt die WebView2-Laufzeit, wird sie nachgeladen. Klappt das nicht, öffnet die App ersatzweise ein Edge-/Chrome-Fenster.
    try
      DownloadTemporaryFile('https://go.microsoft.com/fwlink/p/?LinkId=2124703', 'MicrosoftEdgeWebview2Setup.exe', '', nil);
      Exec(ExpandConstant('{tmp}\MicrosoftEdgeWebview2Setup.exe'), '/silent /install', '', SW_HIDE, ewWaitUntilTerminated, rc);
    except
      Log('WebView2-Installation übersprungen: ' + GetExceptionMessage);
    end;
  end;
end;
