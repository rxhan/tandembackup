; Installationsprogramm für Windows 10/11 (64 Bit)
Unicode true
!include "LogicLib.nsh"
!include "x64.nsh"
!define REG "Software\Microsoft\Windows\CurrentVersion\Uninstall\BruderBackup"
Name "BruderBackup"
OutFile "${AUSGABE}"
RequestExecutionLevel admin
InstallDir "$PROGRAMFILES64\BruderBackup"
SetCompressor /SOLID lzma
LoadLanguageFile "${NSISDIR}\Contrib\Language files\German.nlf"
LoadLanguageFile "${NSISDIR}\Contrib\Language files\English.nlf"
LangString fertig ${LANG_GERMAN} "BruderBackup ist installiert. Jetzt einrichten?"
LangString fertig ${LANG_ENGLISH} "BruderBackup is installed. Set it up now?"
LangString dienst ${LANG_GERMAN} "Der Dienst konnte nicht eingerichtet werden. Bitte den Computer neu starten und die Installation wiederholen."
LangString dienst ${LANG_ENGLISH} "The service could not be set up. Please restart the computer and run the installer again."
LangString bleibt ${LANG_GERMAN} "Das Passwort deiner Sicherungen bleibt in C:\ProgramData\BruderBackup erhalten. Lösche den Ordner erst, wenn du das Notfallblatt sicher hast."
LangString bleibt ${LANG_ENGLISH} "The password of your backups is kept in C:\ProgramData\BruderBackup. Delete that folder only if your emergency sheet is safe."
Page directory
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles

Section
  ${IfNot} ${RunningX64}
    Abort "64 Bit"
  ${EndIf}
  SetRegView 64
  SetShellVarContext all
  SetOutPath "$INSTDIR"
  ; Bei einem Update hält der laufende Dienst die Programmdatei offen.
  ${If} ${FileExists} "$INSTDIR\bruderbackup-agent.exe"
    nsExec::ExecToLog '"$INSTDIR\bruderbackup-agent.exe" dienst-stoppen'
    Pop $0
  ${EndIf}
  File /oname=bruderbackup-agent.exe agent.exe
  File restic.exe
  File LICENSE
  File LICENSE.restic
  WriteUninstaller "$INSTDIR\deinstallieren.exe"
  CreateShortcut "$SMPROGRAMS\BruderBackup.lnk" "$INSTDIR\bruderbackup-agent.exe" "oeffnen" "" "" SW_SHOWMINIMIZED
  WriteRegStr HKLM "${REG}" "DisplayName" "BruderBackup"
  WriteRegStr HKLM "${REG}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${REG}" "Publisher" "BruderBackup"
  WriteRegStr HKLM "${REG}" "UninstallString" '"$INSTDIR\deinstallieren.exe"'
  WriteRegDWORD HKLM "${REG}" "NoModify" 1
  WriteRegDWORD HKLM "${REG}" "NoRepair" 1
  nsExec::ExecToLog '"$INSTDIR\bruderbackup-agent.exe" dienst-installieren'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_ICONSTOP "$(dienst)" /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
  MessageBox MB_YESNO "$(fertig)" /SD IDNO IDNO ende
    Exec '"$INSTDIR\bruderbackup-agent.exe" oeffnen'
  ende:
SectionEnd

Section "Uninstall"
  SetRegView 64
  SetShellVarContext all
  nsExec::ExecToLog '"$INSTDIR\bruderbackup-agent.exe" dienst-entfernen'
  Pop $0
  Delete "$SMPROGRAMS\BruderBackup.lnk"
  Delete "$INSTDIR\bruderbackup-agent.exe"
  Delete "$INSTDIR\restic.exe"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\LICENSE.restic"
  Delete "$INSTDIR\deinstallieren.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKLM "${REG}"
  MessageBox MB_ICONINFORMATION "$(bleibt)" /SD IDOK
SectionEnd
