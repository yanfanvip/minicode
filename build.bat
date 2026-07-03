@echo off
setlocal EnableExtensions EnableDelayedExpansion

rem Build MiniCode release binaries for supported platforms.
rem Requires: Node.js 18+, Go 1.26+, npm
rem Note: linux/arm and linux/386 are excluded — hugot/purego do not support 32-bit.
rem CGO_ENABLED=0 keeps cross-compilation simple (no C toolchain).

set "ROOT=%~dp0"
if "%ROOT:~-1%"=="\" set "ROOT=%ROOT:~0,-1%"
cd /d "%ROOT%"

echo ==^> Building web UI...
pushd "%ROOT%\web"
call npm install
if errorlevel 1 (
  popd
  echo ERROR: npm install failed
  exit /b 1
)
call npm run build
if errorlevel 1 (
  popd
  echo ERROR: npm run build failed
  exit /b 1
)
popd

rem Remove stale release binaries accidentally written into web/dist by older scripts.
del /q "%ROOT%\web\dist\minicode-*" 2>nul
del /q "%ROOT%\web\dist\*.exe" 2>nul

if not exist "%ROOT%\dist" mkdir "%ROOT%\dist"

echo ==^> Building Go binaries (CGO_ENABLED=0)...
call :build_one linux amd64 minicode-linux-amd64
if errorlevel 1 exit /b 1
call :build_one windows amd64 minicode-windows-amd64.exe
if errorlevel 1 exit /b 1

echo ==^> Done. Artifacts in %ROOT%\dist\
dir /b "%ROOT%\dist"
exit /b 0

:build_one
set "GOOS=%~1"
set "GOARCH=%~2"
set "OUT=%~3"
set "GOARM="
set "CGO_ENABLED=0"
echo ==^> %GOOS%/%GOARCH% -^> dist\%OUT%
cd /d "%ROOT%"
go build -ldflags "-s -w" -o "%ROOT%\dist\%OUT%" .
if errorlevel 1 (
  echo ERROR: go build failed for %GOOS%/%GOARCH%
  exit /b 1
)
exit /b 0
