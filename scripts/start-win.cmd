@echo off
setlocal
cd /d "%~dp0.."

rem ============================================================
rem  Double-click this file: build if needed -> start server
rem  (separate window) -> wait until ready -> open login page
rem  Close the minimized "ERP Server" window to stop.
rem  (Messages are ASCII on purpose: batch + chcp + UTF-8
rem   is unreliable on Windows with non-ASCII text.)
rem ============================================================

set "PORT=8080"
for /f "tokens=2 delims==" %%a in ('findstr /b "PORT=" .env 2^>nul') do set "PORT=%%a"

rem already running? just open the page
curl.exe -s -o NUL -m 3 "http://127.0.0.1:%PORT%/healthz"
if not errorlevel 1 goto open

if exist "bin\erp-server.exe" goto start

echo [1/3] first run, building (5-20s) ...
set "GO=go"
where go >nul 2>nul || set "GO=C:\Program Files\Go\bin\go.exe"
if not exist "%GO%" goto no_go
call "%GO%" build -o bin\erp-server.exe .\cmd\server
if errorlevel 1 goto build_fail

:start
echo [2/3] starting server in a separate (minimized) window ...
start "ERP Server" /min "bin\erp-server.exe"

echo [3/3] waiting for health check ...
set /a tries=0
:wait
timeout /t 1 >nul
curl.exe -s -o NUL -m 2 "http://127.0.0.1:%PORT%/healthz"
if not errorlevel 1 goto open
set /a tries+=1
if %tries% lss 20 goto wait
echo.
echo [FAILED] not ready in 20s. Open the minimized "ERP Server" window
echo          to see the error. Most common cause: DB_DSN in .env.
echo.
if not "%NO_PAUSE%"=="1" pause
exit /b 1

:open
if "%NO_BROWSER%"=="1" goto done
start "" "http://127.0.0.1:%PORT%/"

:done
echo.
echo  URL      : http://127.0.0.1:%PORT%/   (redirects to login when not signed in)
echo  Account  : admin / admin123
echo  Stop     : close the minimized "ERP Server" window, or run scripts\stop-win.cmd
echo.
if not "%NO_PAUSE%"=="1" pause
exit /b 0

:no_go
echo [FAILED] Go not found. Install Go or add go.exe to PATH.
if not "%NO_PAUSE%"=="1" pause
exit /b 1

:build_fail
echo [FAILED] build error, see the message above.
if not "%NO_PAUSE%"=="1" pause
exit /b 1
