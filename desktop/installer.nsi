; Stockroom for Windows installer. Built by scripts/build.sh with:
;   makensis -DVERSION=1.2.3 -DSRC=<folder with Stockroom.exe and guides> -DOUT=<setup.exe> desktop/installer.nsi
; Installs for the current user (no administrator rights needed), like most modern apps.
Unicode true
!include "MUI2.nsh"

!ifndef VERSION
  !define VERSION "0.0.0"
!endif

Name "Stockroom"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\Stockroom"
InstallDirRegKey HKCU "Software\Stockroom" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "Stockroom ${VERSION}"

!define MUI_ICON "winres\icon.ico"
!define MUI_UNICON "winres\icon.ico"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TEXT "This installs Stockroom ${VERSION}, inventory software for your business.$\r$\n$\r$\nUse it on its own on this computer, or connect it to your company's Stockroom server.$\r$\n$\r$\nClick Next to continue."
!define MUI_FINISHPAGE_RUN "$INSTDIR\Stockroom.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open Stockroom now"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Stockroom"
VIAddVersionKey "FileDescription" "Stockroom installer"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "Stockroom"

!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\Stockroom"

Section "Stockroom"
  ; If an older version is open, ask it to close so its file can be replaced.
  nsExec::Exec 'taskkill /IM Stockroom.exe'
  Sleep 1500

  SetOutPath "$INSTDIR"
  File "${SRC}\Stockroom.exe"
  File "${SRC}\START-HERE.txt"
  SetOutPath "$INSTDIR\guides"
  File "${SRC}\guides\*.md"
  SetOutPath "$INSTDIR"

  WriteUninstaller "$INSTDIR\Uninstall Stockroom.exe"
  WriteRegStr HKCU "Software\Stockroom" "InstallDir" "$INSTDIR"

  CreateShortcut "$SMPROGRAMS\Stockroom.lnk" "$INSTDIR\Stockroom.exe" "" "$INSTDIR\Stockroom.exe" 0
  CreateShortcut "$SMPROGRAMS\Stockroom settings.lnk" "$INSTDIR\Stockroom.exe" "--choose" "$INSTDIR\Stockroom.exe" 0 SW_SHOWNORMAL "" "Use Stockroom on this computer or connect to your company's server"
  CreateShortcut "$DESKTOP\Stockroom.lnk" "$INSTDIR\Stockroom.exe" "" "$INSTDIR\Stockroom.exe" 0

  ; Shows Stockroom in Settings > Apps, with an Uninstall button.
  WriteRegStr HKCU "${UNINST}" "DisplayName" "Stockroom"
  WriteRegStr HKCU "${UNINST}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST}" "Publisher" "Stockroom"
  WriteRegStr HKCU "${UNINST}" "DisplayIcon" "$INSTDIR\Stockroom.exe"
  WriteRegStr HKCU "${UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "UninstallString" '"$INSTDIR\Uninstall Stockroom.exe"'
  WriteRegDWORD HKCU "${UNINST}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST}" "NoRepair" 1
  WriteRegDWORD HKCU "${UNINST}" "EstimatedSize" 20000
SectionEnd

Section "Uninstall"
  nsExec::Exec 'taskkill /IM Stockroom.exe'
  Sleep 1500
  Delete "$INSTDIR\Stockroom.exe"
  Delete "$INSTDIR\START-HERE.txt"
  RMDir /r "$INSTDIR\guides"
  Delete "$INSTDIR\Uninstall Stockroom.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Stockroom.lnk"
  Delete "$SMPROGRAMS\Stockroom settings.lnk"
  Delete "$DESKTOP\Stockroom.lnk"
  DeleteRegKey HKCU "${UNINST}"
  DeleteRegKey HKCU "Software\Stockroom"
  ; The inventory itself (in %AppData%\Stockroom) is kept, so reinstalling brings everything back.
SectionEnd
