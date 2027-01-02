#ifndef AppVersion
  #define AppVersion "0.2.10"
#endif
#ifndef SourceDir
  #define SourceDir "..\..\dist\Tenebraefy-" + AppVersion + "-windows-x86_64"
#endif
#ifndef OutputDir
  #define OutputDir "..\..\dist"
#endif

[Setup]
AppId={{9E5C5E1C-4B24-4A6D-9B2A-7F1A8E7D2B01}
AppName=Tenebraefy
AppVersion={#AppVersion}
AppVerName=Tenebraefy {#AppVersion}
AppPublisher=Tenebraefy Contributors
AppPublisherURL=https://github.com/tenebraemiles/tenebraefy
AppSupportURL=https://github.com/tenebraemiles/tenebraefy/issues
AppUpdatesURL=https://github.com/tenebraemiles/tenebraefy/releases
DefaultDirName={autopf}\Tenebraefy
DefaultGroupName=Tenebraefy
AllowNoIcons=yes
LicenseFile=..\..\LICENSE
OutputDir={#OutputDir}
OutputBaseFilename=Tenebraefy-{#AppVersion}-windows-x86_64-setup
SetupIconFile=..\..\assets\tenebraefy.ico
UninstallDisplayIcon={app}\tenebraefy.exe
UninstallDisplayName=Tenebraefy
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#SourceDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{group}\Tenebraefy"; Filename: "{app}\tenebraefy.exe"
Name: "{group}\{cm:UninstallProgram,Tenebraefy}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\Tenebraefy"; Filename: "{app}\tenebraefy.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\tenebraefy.exe"; Description: "{cm:LaunchProgram,Tenebraefy}"; Flags: nowait postinstall skipifsilent
