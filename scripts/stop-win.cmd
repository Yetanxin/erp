@echo off
setlocal
cd /d "%~dp0.."

taskkill /IM erp-server.exe /F >nul 2>nul
if errorlevel 1 (
  echo No running server found.
) else (
  echo Server stopped.
)
timeout /t 2 >nul
