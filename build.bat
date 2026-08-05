@echo off
setlocal EnableExtensions EnableDelayedExpansion

rem Build MiniCode release binaries for supported platforms.
rem Requires: Node.js 18+, Go 1.26+, npm
rem Note: linux/arm and linux/386 are excluded — hugot/purego do not support 32-bit.
rem CGO_ENABLED=0 keeps cross-compilation simple (no C toolchain).
rem
rem GRAMMAR_TAGS selects which tree-sitter grammars are embedded. gotreesitter
rem embeds all ~206 by default, about 20 MB of the binary; grammar_set_core keeps the
rem ~55 mainstream languages, which covers every language with a hand-written
rem extractor here. Set GRAMMAR_TAGS to empty to embed all of them again.

set "ROOT=%~dp0"
if "%ROOT:~-1%"=="\" set "ROOT=%ROOT:~0,-1%"

rem Re-entry for one cross-compilation target, spawned in parallel below.
if /i "%~1"=="--build-one" goto :build_one

if not defined GRAMMAR_TAGS set "GRAMMAR_TAGS=grammar_set_core"
cd /d "%ROOT%"

echo ==^> Building web UI...
pushd "%ROOT%\web"

rem npm install is skipped when the lockfile has not moved since the last one.
rem Delete web\node_modules\.lock-stamp to force it.
set "LOCK_HASH="
for /f "skip=1 delims=" %%H in ('certutil -hashfile "%ROOT%\web\package-lock.json" SHA256') do (
  if not defined LOCK_HASH set "LOCK_HASH=%%H"
)
set "LOCK_HASH=!LOCK_HASH: =!"
set "STAMP=%ROOT%\web\node_modules\.lock-stamp"
set "STAMP_HASH="
if exist "!STAMP!" set /p STAMP_HASH=<"!STAMP!"

if not exist "%ROOT%\web\node_modules" goto :npm_install
if not "!STAMP_HASH!"=="!LOCK_HASH!" goto :npm_install
echo ==^> Dependencies up to date (package-lock.json unchanged)
goto :npm_done

:npm_install
call npm install
if errorlevel 1 (
  popd
  echo ERROR: npm install failed
  exit /b 1
)
>"!STAMP!" echo !LOCK_HASH!

:npm_done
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
del /q "%ROOT%\dist\*.status" 2>nul

echo ==^> Building Go binaries (CGO_ENABLED=0, tags='!GRAMMAR_TAGS!')...

rem The targets share nothing — a separate build cache entry per GOOS, separate
rem output files — so they run at once. Each writes its exit code to a .status file,
rem which is how a spawned cmd reports back.
rem
rem The child is invoked as ".\build.bat" rather than "%~f0": the working directory is
rem already ROOT, and a relative name has no spaces, so nothing needs quoting — start
rem re-parses quotes in its own arguments and a quoted path there gets merged into the
rem command name. The ".\" is required: with NoDefaultCurrentDirectoryInExePath set,
rem cmd does not search the working directory for a bare name.
set "OUT_LINUX=minicode-linux-amd64"
set "OUT_WINDOWS=minicode-windows-amd64.exe"
echo ==^> linux/amd64 -^> dist\!OUT_LINUX!
start /b "" cmd /c .\build.bat --build-one linux amd64 !OUT_LINUX!
echo ==^> windows/amd64 -^> dist\!OUT_WINDOWS!
start /b "" cmd /c .\build.bat --build-one windows amd64 !OUT_WINDOWS!

rem Poll rather than sleep-then-check, so a warm cache finishes in about a second.
set /a WAITED=0
:wait_builds
if exist "%ROOT%\dist\!OUT_LINUX!.status" if exist "%ROOT%\dist\!OUT_WINDOWS!.status" goto :collect_builds
set /a WAITED+=1
if !WAITED! gtr 900 (
  echo ERROR: timed out waiting for go build
  exit /b 1
)
ping -n 2 127.0.0.1 >nul
goto :wait_builds

:collect_builds
set "FAILED=0"
for %%T in (!OUT_LINUX! !OUT_WINDOWS!) do (
  set "RC="
  set /p RC=<"%ROOT%\dist\%%T.status"
  if not "!RC!"=="0" (
    echo ERROR: go build failed for %%T ^(exit !RC!^)
    set "FAILED=1"
  )
)
del /q "%ROOT%\dist\*.status" 2>nul
if not "!FAILED!"=="0" exit /b 1

echo ==^> Done. Artifacts in %ROOT%\dist\
dir /b "%ROOT%\dist"
exit /b 0

:build_one
set "GOOS=%~2"
set "GOARCH=%~3"
set "OUT=%~4"
set "GOARM="
set "CGO_ENABLED=0"
cd /d "%ROOT%"
go build -tags "%GRAMMAR_TAGS%" -ldflags "-s -w" -o "%ROOT%\dist\%OUT%" .
set "RC=!errorlevel!"
>"%ROOT%\dist\%OUT%.status" echo !RC!
exit /b !RC!
