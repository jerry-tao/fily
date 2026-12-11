Unicode True
RequestExecutionLevel user
Name "Fily"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\Fily"
Icon "${ICON}"
UninstallIcon "${ICON}"
SetCompressor /SOLID lzma
!include "MUI2.nsh"
!include "x64.nsh"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Fily"
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\Fily.exe"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

; Both upgrade and uninstall require the running process to release its files.
!macro CheckClosed
  IfFileExists "$INSTDIR\Fily.exe" 0 ready
  retry:
    ClearErrors
    FileOpen $0 "$INSTDIR\Fily.exe" a
    IfErrors busy
    FileClose $0
    Goto ready
  busy:
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "请先从托盘退出 Fily，再点重试。$\nQuit Fily from the tray before continuing." /SD IDCANCEL IDRETRY retry
    Abort
  ready:
!macroend

Function .onInit
  StrCpy $INSTDIR "$LOCALAPPDATA\Programs\Fily"
  ${IfNot} ${RunningX64}
    MessageBox MB_OK "Fily requires 64-bit Windows." /SD IDOK
    Abort
  ${EndIf}
  !insertmacro CheckClosed
FunctionEnd

Function un.onInit
  !insertmacro CheckClosed
FunctionEnd

Section
  SetRegView 64
  SetOutPath "$INSTDIR"
  RMDir /r "$INSTDIR\dist"
  RMDir /r "$INSTDIR\media"
  File /r "${PAYLOAD}\*"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortCut "$SMPROGRAMS\Fily.lnk" "$INSTDIR\Fily.exe" "" "$INSTDIR\Fily.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "Fily"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\Fily.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd

Section "Uninstall"
  SetRegView 64
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Fily"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  Delete "$SMPROGRAMS\Fily.lnk"
  Delete "$INSTDIR\libopencv_world4100.dll"
  Delete "$INSTDIR\libstdc++-6.dll"
  Delete "$INSTDIR\libgcc_s_seh-1.dll"
  Delete "$INSTDIR\libwinpthread-1.dll"
  Delete "$INSTDIR\Fily.exe"
  Delete "$INSTDIR\Fily.ico"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir /r "$INSTDIR\dist"
  RMDir /r "$INSTDIR\media"
  RMDir "$INSTDIR"
SectionEnd
