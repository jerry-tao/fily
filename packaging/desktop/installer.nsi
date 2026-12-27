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
!include "nsDialogs.nsh"
!include "StrFunc.nsh"
${StrRep}
!define MUI_LANGDLL_REGISTRY_ROOT HKCU
!define MUI_LANGDLL_REGISTRY_KEY "${UNINSTALL_KEY}"
!define MUI_LANGDLL_REGISTRY_VALUENAME "InstallerLanguage"
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE ValidateInstallDir
!insertmacro MUI_PAGE_DIRECTORY
Page custom AllowedDirPageCreate AllowedDirPageLeave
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

LangString AllowedTitle ${LANG_SIMPCHINESE} "选择允许访问的目录"
LangString AllowedTitle ${LANG_ENGLISH} "Choose Allowed Storage Folder"
LangString AllowedSubtitle ${LANG_SIMPCHINESE} "为了保护磁盘安全，Fily 只能访问您手动授权的目录。"
LangString AllowedSubtitle ${LANG_ENGLISH} "To protect your files, Fily can only access folders you authorize."
LangString AllowedDesc ${LANG_SIMPCHINESE} "请选择一个用于存放或管理文件的目录（不能选择系统盘根目录、Windows 或 Program Files 目录）。安装完成后，您随时可以在托盘图标右键菜单中添加或移除目录。"
LangString AllowedDesc ${LANG_ENGLISH} "Choose a folder Fily is allowed to access (system drive root, Windows, and Program Files are not permitted). After installation, you can add or remove folders anytime from the tray menu."
LangString AllowedExistingHint ${LANG_SIMPCHINESE} "检测到已有目录白名单配置。可直接点击下一步保留现有配置，或重新选择一个新目录覆盖。"
LangString AllowedExistingHint ${LANG_ENGLISH} "An existing allowed-folder configuration was found. Click Next to keep it, or choose a folder to replace it."
LangString AllowedBrowse ${LANG_SIMPCHINESE} "浏览..."
LangString AllowedBrowse ${LANG_ENGLISH} "Browse..."
LangString AllowedPickPrompt ${LANG_SIMPCHINESE} "请选择允许 Fily 访问的目录"
LangString AllowedPickPrompt ${LANG_ENGLISH} "Select a folder Fily is allowed to access"
LangString AllowedRequired ${LANG_SIMPCHINESE} "请先选择一个允许 Fily 访问的目录。"
LangString AllowedRequired ${LANG_ENGLISH} "Please choose an allowed folder for Fily first."
LangString AllowedNotFound ${LANG_SIMPCHINESE} "所选目录不存在，请选择一个已存在的目录。"
LangString AllowedNotFound ${LANG_ENGLISH} "The selected folder does not exist. Please choose an existing folder."
LangString AllowedForbidden ${LANG_SIMPCHINESE} "不能选择系统盘根目录、Windows、Program Files 或 Fily 应用数据目录。请选择其他数据目录。"
LangString AllowedForbidden ${LANG_ENGLISH} "System drive root, Windows, Program Files, and Fily's own data folder cannot be selected. Choose another folder."

Var IsUpgrade
Var AllowedDialog
Var AllowedInput
Var AllowedBrowseBtn
Var AllowedDir
Var HasExistingRoots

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

Function AllowedDirPageCreate
  !insertmacro MUI_HEADER_TEXT "$(AllowedTitle)" "$(AllowedSubtitle)"
  nsDialogs::Create 1018
  Pop $AllowedDialog
  ${If} $AllowedDialog == error
    Abort
  ${EndIf}

  StrCpy $HasExistingRoots 0
  ${If} ${FileExists} "$LOCALAPPDATA\Fily\Data\allowed-roots.json"
    StrCpy $HasExistingRoots 1
  ${EndIf}

  ${If} $HasExistingRoots == 1
    ${NSD_CreateLabel} 0 0 100% 42u "$(AllowedExistingHint)"
  ${Else}
    ${NSD_CreateLabel} 0 0 100% 42u "$(AllowedDesc)"
  ${EndIf}
  Pop $0

  ${NSD_CreateDirRequest} 0 50u 78% 13u "$AllowedDir"
  Pop $AllowedInput

  ${NSD_CreateBrowseButton} 80% 49u 20% 15u "$(AllowedBrowse)"
  Pop $AllowedBrowseBtn
  ${NSD_OnClick} $AllowedBrowseBtn AllowedDirBrowse

  nsDialogs::Show
FunctionEnd

Function AllowedDirBrowse
  ${NSD_GetText} $AllowedInput $0
  nsDialogs::SelectFolderDialog "$(AllowedPickPrompt)" "$0"
  Pop $1
  ${If} $1 != error
    ${NSD_SetText} $AllowedInput "$1"
  ${EndIf}
FunctionEnd

; Check if $1 is equal to or inside $2 (case-insensitive). Sets $3 to 1 if forbidden.
Function CheckForbiddenPrefix
  StrCpy $3 0
  ${If} $2 == ""
    Return
  ${EndIf}
  ${If} $1 == $2
    StrCpy $3 1
    Return
  ${EndIf}
  StrLen $4 "$2\"
  StrCpy $5 $1 $4
  ${If} $5 == "$2\"
    StrCpy $3 1
  ${EndIf}
FunctionEnd

Function AllowedDirPageLeave
  ${NSD_GetText} $AllowedInput $AllowedDir
  ${If} $AllowedDir == ""
    ${If} $HasExistingRoots == 1
      Return
    ${EndIf}
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(AllowedRequired)" /SD IDOK
    Abort
  ${EndIf}

  ; Strip trailing backslash except for drive root like "D:\".
  StrLen $0 $AllowedDir
  ${If} $0 > 3
    StrCpy $1 $AllowedDir 1 -1
    ${If} $1 == "\"
      IntOp $0 $0 - 1
      StrCpy $AllowedDir $AllowedDir $0
    ${EndIf}
  ${EndIf}

  ${IfNot} ${FileExists} "$AllowedDir\*.*"
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(AllowedNotFound)" /SD IDOK
    Abort
  ${EndIf}

  ; Reject system drive root (e.g. C:\), Windows, Program Files, AppData, and Fily Data dir.
  StrCpy $0 $WINDIR 3
  StrCpy $1 $AllowedDir
  ${If} $1 == $0
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(AllowedForbidden)" /SD IDOK
    Abort
  ${EndIf}

  StrCpy $2 "$WINDIR"
  Call CheckForbiddenPrefix
  ${If} $3 == 1
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(AllowedForbidden)" /SD IDOK
    Abort
  ${EndIf}

  StrCpy $2 "$PROGRAMFILES"
  Call CheckForbiddenPrefix
  ${If} $3 == 1
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(AllowedForbidden)" /SD IDOK
    Abort
  ${EndIf}

  StrCpy $2 "$PROGRAMFILES64"
  Call CheckForbiddenPrefix
  ${If} $3 == 1
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(AllowedForbidden)" /SD IDOK
    Abort
  ${EndIf}

  StrCpy $2 "$APPDATA"
  Call CheckForbiddenPrefix
  ${If} $3 == 1
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(AllowedForbidden)" /SD IDOK
    Abort
  ${EndIf}

  StrCpy $2 "$LOCALAPPDATA\Fily\Data"
  Call CheckForbiddenPrefix
  ${If} $3 == 1
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(AllowedForbidden)" /SD IDOK
    Abort
  ${EndIf}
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
  ${If} $AllowedDir != ""
    CreateDirectory "$LOCALAPPDATA\Fily\Data"
    ${StrRep} $0 "$AllowedDir" "\" "\\"
    ${StrRep} $0 "$0" '"' '\"'
    FileOpen $1 "$LOCALAPPDATA\Fily\Data\allowed-roots.json" w
    FileWriteUTF16LE /BOM $1 '{$\r$\n  "roots": [$\r$\n    "$0"$\r$\n  ]$\r$\n}$\r$\n'
    FileClose $1
  ${EndIf}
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
