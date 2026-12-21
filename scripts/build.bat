@echo off
setlocal
cd /d "%~dp0.."

set "VERSION=dev"
for /f "delims=" %%i in ('git describe --tags --always --dirty 2^>nul') do set "VERSION=%%i"
if "%VERSION%"=="" set "VERSION=dev"

set "COMMIT=unknown"
for /f "delims=" %%i in ('git rev-parse --short HEAD 2^>nul') do set "COMMIT=%%i"

set "BUILD_DATE="
for /f "delims=" %%i in ('powershell -NoProfile -Command "[DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')"') do set "BUILD_DATE=%%i"

set "LDFLAGS=-s -w -X main.buildVersion=%VERSION% -X main.buildDate=%BUILD_DATE% -X main.buildCommit=%COMMIT%"
set "CGO_ENABLED=0"

set "GOOS=windows"
set "GOARCH=amd64"
go build -trimpath -ldflags "%LDFLAGS%" -o bin\gophkeeper-windows-amd64.exe .\cmd\gophkeeper
if errorlevel 1 exit /b %errorlevel%

set "GOOS=linux"
set "GOARCH=amd64"
go build -trimpath -ldflags "%LDFLAGS%" -o bin\gophkeeper-linux-amd64 .\cmd\gophkeeper
if errorlevel 1 exit /b %errorlevel%

echo Built version: %VERSION% (%COMMIT%, %BUILD_DATE%)
echo Windows: bin\gophkeeper-windows-amd64.exe
echo Linux: bin\gophkeeper-linux-amd64
endlocal
