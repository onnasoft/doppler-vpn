; Copyright (C) 2026 Julio Torres
;
; This file is part of Doppler VPN.
;
; Doppler VPN is free software: you can redistribute it and/or modify
; it under the terms of the GNU General Public License as published by
; the Free Software Foundation, either version 3 of the License, or
; (at your option) any later version.
;
; Doppler VPN is distributed in the hope that it will be useful,
; but WITHOUT ANY WARRANTY; without even the implied warranty of
; MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
; GNU General Public License for more details.
;
; You should have received a copy of the GNU General Public License
; along with Doppler VPN.  If not, see <https://www.gnu.org/licenses/>.

; Inno Setup script for the Windows client of Doppler VPN.
;
; Build on Windows with Inno Setup 6 or later, from the folder that holds the
; staged files (see build.sh):
;   ISCC /DMyAppVersion=0.2.0 doppler-vpn.iss
;
; The staging folder must contain: doppler-vpn-gui.exe, doppler-vpn.exe,
; doppler-vpnd.exe, wintun.dll and wintun-LICENSE.txt.
; The service DopplerVPN runs doppler-vpnd.exe, which loads wintun.dll from
; its own folder, so both are installed to {app}.

#ifndef MyAppVersion
  #define MyAppVersion "0.0.0"
#endif

#define MyAppName "Doppler VPN"
#define MyServiceName "DopplerVPN"

[Setup]
AppId={{6E1C2B7A-3D2F-4B8E-9A11-5D0C1E2F3A4B}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher=onnasoft
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
UninstallDisplayIcon={app}\doppler-vpn-gui.exe
OutputDir=dist
OutputBaseFilename=doppler-vpn-setup-{#MyAppVersion}
Compression=lzma2
SolidCompression=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=admin
CloseApplications=yes
RestartApplications=no
WizardStyle=modern
#ifdef SIGN
; build-installer.bat defines SIGN when a certificate is configured (sign.ps1).
SignTool=sign
SignedUninstaller=yes
#endif

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "spanish"; MessagesFile: "compiler:Languages\Spanish.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"
Name: "autostart"; Description: "Start Doppler VPN when I sign in"; GroupDescription: "Options:"; Flags: unchecked

[Files]
Source: "doppler-vpnd.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "doppler-vpn-gui.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "doppler-vpn.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "wintun.dll"; DestDir: "{app}"; Flags: ignoreversion
Source: "wintun-LICENSE.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\doppler-vpn-gui.exe"
Name: "{group}\{cm:UninstallProgram,{#MyAppName}}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\doppler-vpn-gui.exe"; Tasks: desktopicon

[Registry]
Root: HKLM; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "DopplerVPN"; ValueData: """{app}\doppler-vpn-gui.exe"""; Flags: uninsdeletevalue; Tasks: autostart

[Run]
; Register the service (it is already registered after an upgrade, so this may fail; that is fine).
Filename: "{app}\doppler-vpnd.exe"; Parameters: "install"; Flags: runhidden waituntilterminated; StatusMsg: "Registering the Doppler VPN service..."
Filename: "{sys}\sc.exe"; Parameters: "start {#MyServiceName}"; Flags: runhidden waituntilterminated; StatusMsg: "Starting the Doppler VPN service..."
Filename: "{app}\doppler-vpn-gui.exe"; Description: "Open Doppler VPN"; Flags: nowait postinstall skipifsilent

[Code]
// Stops the running service before files are replaced, so an upgrade does not
// hit locked files. A service that is not running makes sc.exe fail, which is
// fine: the copy proceeds either way.
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Exec(ExpandConstant('{sys}\sc.exe'), 'stop {#MyServiceName}', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(3000);
  Result := '';
end;

[UninstallRun]
; Disconnect and stop the service, then remove its registration. The files are
; deleted after these run, so doppler-vpnd.exe is still present here.
Filename: "{sys}\taskkill.exe"; Parameters: "/IM doppler-vpn-gui.exe /F"; Flags: runhidden waituntilterminated; RunOnceId: "StopGui"
Filename: "{sys}\sc.exe"; Parameters: "stop {#MyServiceName}"; Flags: runhidden waituntilterminated; RunOnceId: "StopService"
Filename: "{app}\doppler-vpnd.exe"; Parameters: "remove"; Flags: runhidden waituntilterminated; RunOnceId: "RemoveService"

[UninstallDelete]
Type: filesandordirs; Name: "{commonappdata}\doppler-vpn"
; The folder itself stays only if something else was left in it.
Type: dirifempty; Name: "{app}"
