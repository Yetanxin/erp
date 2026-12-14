@echo off
cd /d "%~dp0"

rem ============================================================
rem  Start BOTH services, each in its own window:
rem    8080 business service   -> close that window to stop it
rem    8081 system admin       -> close that window to stop it
rem  This launcher window exits immediately.
rem ============================================================

start "ERP Server :8080" "%~dp0start-erp.bat"
start "ERP SysAdmin :8081" "%~dp0start-admin.bat"

echo Two windows started (8080 business, 8081 system admin).
timeout /t 2 >nul
exit /b 0
