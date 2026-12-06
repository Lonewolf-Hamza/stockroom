@echo off
rem Removes the Stockroom service. Your data in C:\ProgramData\Stockroom is kept.
net session >nul 2>&1
if errorlevel 1 (
  powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
  exit /b
)
cd /d "%~dp0"
stockroom-server.exe --uninstall-service
echo.
pause
