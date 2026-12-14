@echo off
setlocal EnableExtensions DisableDelayedExpansion
pushd "%~dp0" || exit /b 1

if not defined ISCC if exist ".tools\inno\ISCC.exe" set "ISCC=%CD%\.tools\inno\ISCC.exe"
if not defined ISCC for %%I in (ISCC.exe) do set "ISCC=%%~$PATH:I"

cd "frontend"
if errorlevel 1 goto finish
call npm ci --include=dev --no-audit --no-fund --prefer-offline
if errorlevel 1 goto finish
call npm run build
if errorlevel 1 goto finish
cd ..
if errorlevel 1 goto finish

set "DESKTUN_PACKAGE_CORE="
if not exist "resources\core\manifest.json" goto package
if not exist "resources\core\tun2socks.exe" goto package
if not exist "resources\core\wintun.dll" goto package
set "DESKTUN_PACKAGE_CORE=--core resources/core"

:package
go run ./cmd/desktun-build --skip-frontend --target windows-amd64 --format both %DESKTUN_PACKAGE_CORE%

:finish
set "DESKTUN_PACKAGE_STATUS=%ERRORLEVEL%"
popd
exit /b %DESKTUN_PACKAGE_STATUS%
