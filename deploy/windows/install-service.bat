@echo off
rem Installs Stockroom as a Windows service that starts with the computer.
rem Put the Stockroom folder somewhere permanent first, for example C:\Stockroom.
net session >nul 2>&1
if errorlevel 1 (
  echo Asking for administrator rights...
  powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
  exit /b
)
cd /d "%~dp0"
echo %~dp0 | findstr /i "\\Downloads\\ \\Desktop\\ \\Temp\\" >nul && (
  echo.
  echo   Move this Stockroom folder somewhere permanent first, for example C:\Stockroom,
  echo   then run this again. The service runs the program from where it is now.
  echo.
  pause
  exit /b 1
)
stockroom-server.exe --install-service
echo.
pause
