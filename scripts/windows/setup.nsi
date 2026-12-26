Unicode true
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"
!include "x64.nsh"

Name "Botworks"
OutFile "${OUTPUT_EXE}"
Icon "${APP_ICON}"
InstallDir "$LOCALAPPDATA\Programs\Botworks"
RequestExecutionLevel user
SetCompressor /SOLID lzma
ShowInstDetails show
VIProductVersion "${APP_VERSION}.0"
VIAddVersionKey "ProductName" "Botworks"
VIAddVersionKey "FileDescription" "Botworks Desktop Setup"
VIAddVersionKey "ProductVersion" "${APP_VERSION}"
VIAddVersionKey "FileVersion" "${APP_VERSION}.0"
VIAddVersionKey "LegalCopyright" "Botworks"

!define MUI_ICON "${APP_ICON}"
!define MUI_WELCOMEPAGE_TEXT "Install Botworks for this Windows user. Setup checks the required runtimes, installs the desktop app and adds a Start menu shortcut."
!define MUI_FINISHPAGE_TEXT "Botworks is installed. Open Botworks from the Start menu to get started."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_LANGUAGE "English"

Var InstallArgs

Function .onInit
    ${IfNot} ${IsNativeAMD64}
        MessageBox MB_ICONSTOP|MB_OK "Botworks requires Windows x64." /SD IDOK
        SetErrorLevel 1
        Quit
    ${EndIf}
FunctionEnd

Section "Botworks"
    InitPluginsDir
    SetOutPath "$PLUGINSDIR"
    ; Reuse the release installer, with its verified ZIP embedded locally.
    File "${PACKAGE_ZIP}"
    File "${PACKAGE_HASH}"
    File "${INSTALL_SCRIPT}"

    StrCpy $InstallArgs '-PackageFile "$PLUGINSDIR\Botworks-windows-x64.zip" -InstallDir "$INSTDIR" -LogPath "$TEMP\Botworks-setup.log"'
    IfSilent 0 +2
        StrCpy $InstallArgs '$InstallArgs -Unattended'
    ${GetParameters} $0
    ClearErrors
    ${GetOptions} $0 "/SKIPEMBEDDINGS" $1
    ${IfNot} ${Errors}
        StrCpy $InstallArgs '$InstallArgs -SkipEmbeddings'
    ${EndIf}
    ClearErrors
    ${GetOptions} $0 "/MSYSROOT=" $1
    ${IfNot} ${Errors}
        StrCpy $InstallArgs '$InstallArgs -MsysRoot "$1"'
    ${EndIf}

    DetailPrint "Verifying and installing Botworks..."
    ; Give the native PowerShell process its real System32 executable path.
    ; Sysnative is only visible to WOW64 processes and can break module lookup.
    ${DisableX64FSRedirection}
    nsExec::ExecToLog '"$WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\install-windows.ps1" $InstallArgs'
    Pop $0
    ${EnableX64FSRedirection}
    ${If} $0 != "0"
        DetailPrint "Installation failed (exit $0). See $TEMP\Botworks-setup.log."
        MessageBox MB_ICONSTOP|MB_OK "Botworks installation failed. See $TEMP\Botworks-setup.log for details." /SD IDOK
        SetErrorLevel 1
        Quit
    ${EndIf}
SectionEnd
