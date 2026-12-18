@echo off
REM Usage:
REM   buildwindows.bat          incremental build
REM   buildwindows.bat clean    full rebuild (regenerates Wails bindings)
REM
REM DANGER this script exists to defuse: the app is built AND run in build\bin,
REM so build\bin\chrome-mask-data holds live user data (profiles, cookies, and a
REM 400MB+ kernel) -- but `wails build -clean` DELETES THE WHOLE build\bin. Run
REM raw `wails build -clean` and that data is gone. This wrapper moves the data
REM aside first and puts it back afterwards.
setlocal

set "PATH=%PATH%;%USERPROFILE%\go\bin"

cd /d "%~dp0"

REM Build with the Go version go.mod pins, not whichever newer Go is installed:
REM a release must not change compiler by accident. Plain `wails build` uses the
REM installed Go instead. Install the Wails CLI with `go -C tools install tool`;
REM one from a bare `go install ...@v2.13.0` stops with "package ... without
REM types was imported" on a Go newer than its golang.org/x/tools can read.
for /f "tokens=2" %%T in ('findstr /b /c:"toolchain " go.mod') do set "GOTOOLCHAIN=%%T"

set "CLEANFLAG="
if /i "%~1"=="clean" set "CLEANFLAG=-clean"

set "DATADIR=%~dp0build\bin\chrome-mask-data"
set "STASH=%~dp0build\chrome-mask-data.stash"

if not defined CLEANFLAG goto :build

if not exist "%DATADIR%" goto :build

if exist "%STASH%" (
    echo.
    echo [buildwindows] ERROR: a stash already exists:
    echo                %STASH%
    echo                A previous run was interrupted. Move it back to
    echo                build\bin\chrome-mask-data by hand, then re-run.
    exit /b 1
)
move "%DATADIR%" "%STASH%" >nul
if errorlevel 1 (
    echo.
    echo [buildwindows] ERROR: could not move user data out of harm's way.
    echo                Aborting rather than letting -clean delete it.
    exit /b 1
)
echo [buildwindows] user data stashed for the duration of -clean

:build
wails build %CLEANFLAG%
set "BUILDERR=%errorlevel%"

REM Restore before reporting the build result: the data must come back even if
REM the build failed.
if exist "%STASH%" (
    if not exist "%~dp0build\bin" mkdir "%~dp0build\bin"
    move "%STASH%" "%DATADIR%" >nul
    if errorlevel 1 (
        echo.
        echo [buildwindows] ERROR: build finished but restoring user data failed.
        echo                It is still here, move it back by hand:
        echo                %STASH%
        exit /b 1
    )
    echo [buildwindows] user data restored
)

if not "%BUILDERR%"=="0" (
    echo.
    echo [buildwindows] wails build failed.
    exit /b %BUILDERR%
)

REM Wails generates its JS bindings by executing main() in the module root, which
REM makes main.go open chrome-mask.log and NewApp() mkdir chrome-mask-data there.
REM Both come out empty. Clear them so the repo root keeps only source.
REM Deliberately conservative: `rd` without /s refuses a non-empty directory, and
REM the log is only deleted when it is 0 bytes -- real data is never touched.
if exist "%~dp0chrome-mask-data" rd "%~dp0chrome-mask-data" 2>nul
if exist "%~dp0chrome-mask.log" for %%A in ("%~dp0chrome-mask.log") do if %%~zA EQU 0 del "%%~A"

REM The licences of what is compiled in require their text to travel with the exe.
copy /y "%~dp0THIRD_PARTY_NOTICES.md" "%~dp0build\bin\" >nul
if errorlevel 1 (
    echo [buildwindows] ERROR: could not copy THIRD_PARTY_NOTICES.md next to the exe.
    exit /b 1
)
REM The GPL text and the NOTICE file travel with the binary too.
copy /y "%~dp0LICENSE" "%~dp0build\bin\" >nul
copy /y "%~dp0NOTICE" "%~dp0build\bin\" >nul

REM The binary stays in build\bin and is run from there -- deliberately NOT
REM copied to the repo root. chrome-mask-data\ is resolved relative to the
REM working directory, so running the app from two places would silently create
REM two separate data stores.
echo.
echo [buildwindows] Built: %~dp0build\bin\chrome-mask.exe
echo [buildwindows] Run it from build\bin (data: build\bin\chrome-mask-data).
endlocal
