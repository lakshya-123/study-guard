; Study Guard installer (NSIS 3, Unicode, 64-bit Windows 10 and 11).
; Built by build.sh: makensis -DVERSION=x.y.z -DSRC=<folder with the exes and extension> studyguard.nsi

Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
!include "LogicLib.nsh"

!ifndef VERSION
  !define VERSION "1.0.0"
!endif
!ifndef SRC
  !define SRC "..\dist\files"
!endif
!ifndef OUT
  !define OUT "..\dist\StudyGuard-Setup-${VERSION}.exe"
!endif

!define NAME "Study Guard"
!define REGKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\StudyGuard"
!define CHROMEPOL "SOFTWARE\Policies\Google\Chrome"
!define SVC "StudyGuardWatch"
Var DATADIR

Name "${NAME}"
OutFile "${OUT}"
InstallDir "$PROGRAMFILES64\Study Guard"
RequestExecutionLevel admin
SetCompressor /SOLID lzma
BrandingText "Study Guard ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${NAME}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Study Guard installer"
VIAddVersionKey "LegalCopyright" "Made for personal use"

!define MUI_ICON "${SRC}\app.ico"
!define MUI_UNICON "${SRC}\app.ico"
!define MUI_WELCOMEPAGE_TITLE "Install Study Guard"
!define MUI_WELCOMEPAGE_TEXT "Study Guard counts your study time and off-task time on this laptop, and blocks off-task programs and sites once the day's off-task time is used up.$\r$\n$\r$\nThe installer will:$\r$\n  - start Study Guard for every account at sign-in, with a watchdog service that restarts it,$\r$\n  - turn off Chrome's Incognito and Guest windows and adding new Chrome profiles,$\r$\n  - stop Study Guard itself from using the internet.$\r$\n$\r$\nToday is watch-only: nothing is blocked until tomorrow at 4 AM, unless you start blocking early."
!define MUI_FINISHPAGE_TITLE "Study Guard is installed"
!define MUI_FINISHPAGE_TEXT "Study Guard is starting. Its setup page opens in a moment and shows how to add the Chrome extension.$\r$\n$\r$\nUntil the extension is added, time in Chrome counts as off-task."

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "Study Guard needs 64-bit Windows 10 or 11."
    Abort
  ${EndIf}
  SetRegView 64
FunctionEnd

Function un.onInit
  SetRegView 64
FunctionEnd

Section "Install"
  SetShellVarContext all
  ReadEnvStr $DATADIR "ProgramData"
  StrCmp $DATADIR "" 0 +2
    StrCpy $DATADIR "$APPDATA"
  StrCpy $DATADIR "$DATADIR\StudyGuard"
  ; Stop an older copy first, so its files can be replaced.
  nsExec::Exec 'sc.exe stop ${SVC}'
  Sleep 1500
  nsExec::Exec 'taskkill.exe /F /IM StudyGuard.exe'
  nsExec::Exec 'taskkill.exe /F /IM sgsvc.exe'
  Sleep 800

  SetOutPath "$INSTDIR"
  File "${SRC}\StudyGuard.exe"
  File "${SRC}\sgsvc.exe"
  File "${SRC}\app.ico"
  File "${SRC}\README.txt"
  SetOutPath "$INSTDIR\extension"
  File /r "${SRC}\extension\*.*"
  SetOutPath "$INSTDIR"

  ; Shared data folder: every account can write its study record.
  CreateDirectory "$DATADIR\data"
  nsExec::Exec 'icacls.exe "$DATADIR\data" /grant *S-1-5-32-545:(OI)(CI)M'
  ; Watchdog folder: only Windows and administrators can write; accounts can read.
  CreateDirectory "$DATADIR\alive"
  nsExec::Exec 'icacls.exe "$DATADIR\alive" /inheritance:r /grant:r *S-1-5-18:(OI)(CI)F *S-1-5-32-544:(OI)(CI)F *S-1-5-32-545:(OI)(CI)RX'

  ; Chrome rules for every account.
  WriteRegDWORD HKLM "${CHROMEPOL}" "IncognitoModeAvailability" 1
  WriteRegDWORD HKLM "${CHROMEPOL}" "BrowserGuestModeEnabled" 0
  WriteRegDWORD HKLM "${CHROMEPOL}" "BrowserAddPersonEnabled" 0

  ; Study Guard may not use the internet (it only talks to Chrome on this laptop).
  nsExec::Exec 'netsh.exe advfirewall firewall delete rule name="Study Guard (no internet)"'
  nsExec::Exec 'netsh.exe advfirewall firewall add rule name="Study Guard (no internet)" dir=out action=block program="$INSTDIR\StudyGuard.exe" enable=yes'
  nsExec::Exec 'netsh.exe advfirewall firewall add rule name="Study Guard (no internet)" dir=out action=block program="$INSTDIR\sgsvc.exe" enable=yes'

  ; Start at every sign-in.
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Run" "StudyGuard" '"$INSTDIR\StudyGuard.exe"'

  ; Watchdog service: starts with Windows, restarts itself if stopped by a crash.
  nsExec::Exec 'sc.exe delete ${SVC}'
  Sleep 500
  nsExec::ExecToLog 'sc.exe create ${SVC} binPath= "\"$INSTDIR\sgsvc.exe\"" start= auto DisplayName= "Study Guard watchdog"'
  nsExec::Exec 'sc.exe description ${SVC} "Restarts Study Guard when it is closed and notes when it was not running."'
  nsExec::Exec 'sc.exe failure ${SVC} reset= 86400 actions= restart/5000/restart/5000/restart/30000'
  nsExec::Exec 'sc.exe start ${SVC}'

  ; Start menu
  CreateDirectory "$SMPROGRAMS\Study Guard"
  CreateShortcut "$SMPROGRAMS\Study Guard\Study Guard.lnk" "$INSTDIR\StudyGuard.exe" "--open" "$INSTDIR\app.ico"

  ; Add or remove programs
  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKLM "${REGKEY}" "DisplayName" "${NAME}"
  WriteRegStr HKLM "${REGKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${REGKEY}" "Publisher" "Study Guard"
  WriteRegStr HKLM "${REGKEY}" "DisplayIcon" "$INSTDIR\app.ico"
  WriteRegStr HKLM "${REGKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${REGKEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegDWORD HKLM "${REGKEY}" "NoModify" 1
  WriteRegDWORD HKLM "${REGKEY}" "NoRepair" 1

  ; Start Study Guard as the signed-in person (not as administrator). The watchdog also starts it within a minute.
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\StudyGuard.exe"'
SectionEnd

Section "Uninstall"
  SetShellVarContext all
  ReadEnvStr $DATADIR "ProgramData"
  StrCmp $DATADIR "" 0 +2
    StrCpy $DATADIR "$APPDATA"
  StrCpy $DATADIR "$DATADIR\StudyGuard"
  ; The 60-second wait and typed sentence.
  IfFileExists "$INSTDIR\StudyGuard.exe" 0 +4
    ExecWait '"$INSTDIR\StudyGuard.exe" --confirm-uninstall' $0
    StrCmp $0 "0" +2
      Abort "Study Guard was kept."

  nsExec::Exec 'sc.exe stop ${SVC}'
  Sleep 1500
  nsExec::Exec 'sc.exe delete ${SVC}'
  nsExec::Exec 'taskkill.exe /F /IM StudyGuard.exe'
  nsExec::Exec 'taskkill.exe /F /IM sgsvc.exe'
  Sleep 800

  DeleteRegValue HKLM "Software\Microsoft\Windows\CurrentVersion\Run" "StudyGuard"
  DeleteRegValue HKLM "${CHROMEPOL}" "IncognitoModeAvailability"
  DeleteRegValue HKLM "${CHROMEPOL}" "BrowserGuestModeEnabled"
  DeleteRegValue HKLM "${CHROMEPOL}" "BrowserAddPersonEnabled"
  DeleteRegKey /ifempty HKLM "${CHROMEPOL}"
  nsExec::Exec 'netsh.exe advfirewall firewall delete rule name="Study Guard (no internet)"'

  Delete "$SMPROGRAMS\Study Guard\Study Guard.lnk"
  RMDir "$SMPROGRAMS\Study Guard"
  RMDir /r "$INSTDIR\extension"
  Delete "$INSTDIR\StudyGuard.exe"
  Delete "$INSTDIR\sgsvc.exe"
  Delete "$INSTDIR\app.ico"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKLM "${REGKEY}"

  MessageBox MB_YESNO|MB_ICONQUESTION "Keep your study record (days, subjects and settings) in case you install Study Guard again?" IDYES keep
    RMDir /r "$DATADIR"
  keep:
SectionEnd
