; Installationsprogramm für Windows 10/11 (64 Bit)
Unicode true
!include "LogicLib.nsh"
!include "x64.nsh"
!define REG "Software\Microsoft\Windows\CurrentVersion\Uninstall\TandemBackup"
Name "TandemBackup"
OutFile "${AUSGABE}"
RequestExecutionLevel admin
InstallDir "$PROGRAMFILES64\TandemBackup"
SetCompressor /SOLID lzma
Icon "TandemBackup.ico"
LoadLanguageFile "${NSISDIR}\Contrib\Language files\German.nlf"
LoadLanguageFile "${NSISDIR}\Contrib\Language files\English.nlf"
LangString fertig ${LANG_GERMAN} "TandemBackup ist installiert. Jetzt einrichten?"
LangString fertig ${LANG_ENGLISH} "TandemBackup is installed. Set it up now?"
LangString dienst ${LANG_GERMAN} "Der Dienst konnte nicht eingerichtet werden. Bitte den Computer neu starten und die Installation wiederholen."
LangString dienst ${LANG_ENGLISH} "The service could not be set up. Please restart the computer and run the installer again."
LangString bleibt ${LANG_GERMAN} "Das Passwort deiner Sicherungen bleibt in C:\ProgramData\TandemBackup erhalten. Lösche den Ordner erst, wenn du das Notfallblatt sicher hast."
LangString bleibt ${LANG_ENGLISH} "The password of your backups is kept in C:\ProgramData\TandemBackup. Delete that folder only if your emergency sheet is safe."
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
  ; Offene Fenster und Symbole halten das Programm fest.
  nsExec::ExecToLog 'taskkill /f /im TandemBackup.exe'
  Pop $0
  ; Bei einem Update hält der laufende Dienst die Programmdatei offen.
  ${If} ${FileExists} "$INSTDIR\tandembackup-agent.exe"
    nsExec::ExecToLog '"$INSTDIR\tandembackup-agent.exe" dienst-stoppen'
    Pop $0
  ${EndIf}
  File /oname=tandembackup-agent.exe agent.exe
  File restic.exe
  File TandemBackup.exe
  File LICENSE
  File LICENSE.restic
  WriteUninstaller "$INSTDIR\deinstallieren.exe"
  CreateShortcut "$SMPROGRAMS\TandemBackup.lnk" "$INSTDIR\TandemBackup.exe" "--einstellungen"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Run" "TandemBackup" '"$INSTDIR\TandemBackup.exe"'
  WriteRegStr HKLM "${REG}" "DisplayName" "TandemBackup"
  WriteRegStr HKLM "${REG}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${REG}" "Publisher" "TandemBackup"
  WriteRegStr HKLM "${REG}" "UninstallString" '"$INSTDIR\deinstallieren.exe"'
  WriteRegDWORD HKLM "${REG}" "NoModify" 1
  WriteRegDWORD HKLM "${REG}" "NoRepair" 1
  nsExec::ExecToLog '"$INSTDIR\tandembackup-agent.exe" dienst-installieren'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_ICONSTOP "$(dienst)" /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
  ; Über den Explorer startet das Symbol ohne die Administratorrechte der Installation.
  IfSilent +2
    Exec '"$WINDIR\explorer.exe" "$INSTDIR\TandemBackup.exe"'
  MessageBox MB_YESNO "$(fertig)" /SD IDNO IDNO ende
    Exec '"$INSTDIR\TandemBackup.exe" --einstellungen'
  ende:
SectionEnd

Section "Uninstall"
  SetRegView 64
  SetShellVarContext all
  nsExec::ExecToLog '"$INSTDIR\tandembackup-agent.exe" dienst-entfernen'
  Pop $0
  nsExec::ExecToLog 'taskkill /f /im TandemBackup.exe'
  Pop $0
  DeleteRegValue HKLM "Software\Microsoft\Windows\CurrentVersion\Run" "TandemBackup"
  Delete "$SMPROGRAMS\TandemBackup.lnk"
  Delete "$INSTDIR\TandemBackup.exe"
  Delete "$INSTDIR\tandembackup-agent.exe"
  Delete "$INSTDIR\restic.exe"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\LICENSE.restic"
  Delete "$INSTDIR\deinstallieren.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKLM "${REG}"
  MessageBox MB_ICONINFORMATION "$(bleibt)" /SD IDOK
SectionEnd
