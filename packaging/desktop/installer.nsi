Unicode True
RequestExecutionLevel user
Name "Fily"
OutFile "${OUTPUT}"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Fily"
InstallDir "$LOCALAPPDATA\Programs\Fily"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
Icon "${ICON}"
UninstallIcon "${ICON}"
SetCompressor /SOLID lzma
!include "MUI2.nsh"
!include "x64.nsh"
!define MUI_LANGDLL_REGISTRY_ROOT HKCU
!define MUI_LANGDLL_REGISTRY_KEY "${UNINSTALL_KEY}"
!define MUI_LANGDLL_REGISTRY_VALUENAME "InstallerLanguage"
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE ValidateInstallDir
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\Fily.exe"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

LangString DirectoryInUse ${LANG_SIMPCHINESE} "此目录已有其他文件。请选择一个空目录，或选择已安装 Fily 的目录。"
LangString DirectoryInUse ${LANG_ENGLISH} "This folder contains other files. Choose an empty folder or the existing Fily installation."
LangString CannotWrite ${LANG_SIMPCHINESE} "无法写入此目录。请检查权限，或选择当前用户可写入的目录。"
LangString CannotWrite ${LANG_ENGLISH} "Cannot write to this folder. Check the permissions or choose a writable folder."

LangString QuitFirst ${LANG_SIMPCHINESE} "请先从托盘退出 Fily，再点重试。"
LangString QuitFirst ${LANG_ENGLISH} "Quit Fily from the tray, then click Retry."
LangString Requires64 ${LANG_SIMPCHINESE} "Fily 需要 64 位 Windows。"
LangString Requires64 ${LANG_ENGLISH} "Fily requires 64-bit Windows."

Var IsUpgrade

Function ValidateInstallDir
  ; Only an existing Fily install owns the dist and media directories we replace.
  ; Older installers already registered UninstallString, but not InstallLocation.
  SetRegView 64
  ReadRegStr $0 HKCU "${UNINSTALL_KEY}" "UninstallString"
  StrCpy $IsUpgrade 0
  ${If} $0 == '"$INSTDIR\Uninstall.exe"'
  ${AndIf} ${FileExists} "$INSTDIR\Uninstall.exe"
    StrCpy $IsUpgrade 1
  ${ElseIf} ${FileExists} "$INSTDIR\*.*"
    System::Call 'shlwapi::PathIsDirectoryEmptyW(w "$INSTDIR") i.r0'
    ${If} $0 == 0
      MessageBox MB_OK|MB_ICONEXCLAMATION "$(DirectoryInUse)" /SD IDOK
      Abort
    ${EndIf}
  ${EndIf}
  ClearErrors
  CreateDirectory "$INSTDIR"
  GetTempFileName $0 "$INSTDIR"
  ${If} ${Errors}
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(CannotWrite)" /SD IDOK
    Abort
  ${EndIf}
  Delete "$0"
FunctionEnd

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
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(QuitFirst)" /SD IDCANCEL IDRETRY retry
    Abort
  ready:
!macroend

Function .onInit
  SetRegView 64
  !insertmacro MUI_LANGDLL_DISPLAY
  ${IfNot} ${RunningX64}
    MessageBox MB_OK "$(Requires64)" /SD IDOK
    Abort
  ${EndIf}
FunctionEnd

Function un.onInit
  SetRegView 64
  !insertmacro MUI_UNGETLANGUAGE
  !insertmacro CheckClosed
FunctionEnd

Section
  SetRegView 64
  ; Silent installs skip the directory page. Check the final path before writing.
  ${If} ${Silent}
    Call ValidateInstallDir
  ${EndIf}
  !insertmacro CheckClosed
  SetOutPath "$INSTDIR"
  ${If} $IsUpgrade == 1
    RMDir /r "$INSTDIR\dist"
    RMDir /r "$INSTDIR\media"
  ${EndIf}
  File /r "${PAYLOAD}\*"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortCut "$SMPROGRAMS\Fily.lnk" "$INSTDIR\Fily.exe" "" "$INSTDIR\Fily.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "Fily"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\Fily.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd

Section "Uninstall"
  SetRegView 64
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Fily"
  DeleteRegValue HKCU "${UNINSTALL_KEY}" "InstallerLanguage"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  Delete "$SMPROGRAMS\Fily.lnk"
  Delete "$INSTDIR\${OPENCV_DLL}"
  Delete "$INSTDIR\libstdc++-6.dll"
  Delete "$INSTDIR\libgcc_s_seh-1.dll"
  Delete "$INSTDIR\libwinpthread-1.dll"
  Delete "$INSTDIR\Fily.exe"
  Delete "$INSTDIR\Fily.ico"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\NOTICE"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir /r "$INSTDIR\dist"
  RMDir /r "$INSTDIR\media"
  RMDir "$INSTDIR"
SectionEnd
