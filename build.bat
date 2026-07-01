@echo off

setlocal EnableExtensions

cd /d "%~dp0"



rem Build MiniCode for all supported platforms.

rem Requires: Node.js 18+, Go 1.26+, npm

rem Note: linux/arm and linux/386 are excluded — hugot/purego do not support 32-bit.

rem CGO_ENABLED=0 keeps cross-compilation simple (no C toolchain).
rem Unix PTY uses creack/pty; Windows uses go-pty (ConPTY, also CGO-free).



echo ==^> Building web UI...

cd web

call npm install

if errorlevel 1 exit /b 1

call npm run build

if errorlevel 1 exit /b 1

cd ..



if not exist dist mkdir dist



call :build linux amd64 minicode-linux-amd64

if errorlevel 1 exit /b 1

call :build windows amd64 minicode-windows-amd64.exe

if errorlevel 1 exit /b 1



echo ==^> Done. Artifacts in dist\

dir /b dist

exit /b 0



:build

set GOOS=%~1

set GOARCH=%~2

set OUT=%~3

set GOARM=

set CGO_ENABLED=0

echo ==^> %GOOS%/%GOARCH% -^> dist\%OUT%

go build -ldflags "-s -w" -o dist\%OUT% .

exit /b %ERRORLEVEL%

