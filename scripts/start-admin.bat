@echo off
chcp 65001 >nul
title ERP SysAdmin :8081
cd /d "%~dp0.."

rem ============================================================
rem  System admin service (8081): account sets / users / roles.
rem  Runs in THIS window: close the window (or Ctrl+C) to stop.
rem  ERP_NO_RUN=1 -> build only (no server, no browser).
rem ============================================================

set "PORT=8081"
for /f "tokens=2 delims==" %%a in ('findstr /b "ADMIN_PORT=" .env 2^>nul') do set "PORT=%%a"

curl.exe -s -o NUL -m 2 "http://127.0.0.1:%PORT%/healthz"
if not errorlevel 1 goto running

set "GO="
where go >nul 2>nul
if not errorlevel 1 set "GO=go"
if not defined GO if exist "C:\Program Files\Go\bin\go.exe" set "GO=C:\Program Files\Go\bin\go.exe"
if not defined GO goto nogo

echo Building admin service...
call "%GO%" build -o bin\erp-admin.exe .\cmd\admin
if errorlevel 1 goto buildfail

if "%ERP_NO_RUN%"=="1" (
  echo [debug] build ok, server not started.
  exit /b 0
)

if not "%NO_BROWSER%"=="1" start "" /b powershell -NoProfile -WindowStyle Hidden -Command "Start-Sleep -Seconds 2; Start-Process 'http://127.0.0.1:%PORT%/'"

echo.
echo   SysAdmin : http://127.0.0.1:%PORT%/    sysadmin / sys123456
echo   Stop     : close this window  (or Ctrl+C)
echo.
bin\erp-admin.exe

echo.
echo Admin server stopped.
if not "%ERP_NO_RUN%"=="1" pause
exit /b 0

:running
echo Already running: http://127.0.0.1:%PORT%/
if not "%NO_BROWSER%"=="1" start "" "http://127.0.0.1:%PORT%/"
timeout /t 2 >nul
exit /b 0

:nogo
echo [ERROR] Go not found.
if not "%ERP_NO_RUN%"=="1" pause
exit /b 1

:buildfail
echo [ERROR] Build failed. See messages above.
if not "%ERP_NO_RUN%"=="1" pause
exit /b 1
