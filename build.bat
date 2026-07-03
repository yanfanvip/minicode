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



rem Ensure go-winres is available for embedding Windows manifest & version info.
rem This helps reduce antivirus false positives on Windows builds.
where go-winres >nul 2>nul
if errorlevel 1 (
    echo ==^> Installing go-winres...
    call go install github.com/tc-hib/go-winres@latest
    if errorlevel 1 exit /b 1
)

call :build linux amd64 minicode-linux-amd64

if errorlevel 1 exit /b 1

rem Windows build: embed manifest and version info via go-winres.
echo ==^> Generating Windows resources (manifest + version info)...
cd winres
call go-winres make --arch amd64
if errorlevel 1 (
    echo ==^> go-winres failed, building without Windows resources
    cd ..
    goto :build_windows_fallback
)
cd ..

:build_windows_fallback
call :build windows amd64 minicode-windows-amd64.exe

if errorlevel 1 exit /b 1

rem Clean up generated .syso files
del /q winres\rsrc_windows_*.syso 2>nul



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

