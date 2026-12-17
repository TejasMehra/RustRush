@echo off
rem Called in the same shell as the tests so rustc inherits MSVC and SDK paths.
set "VS_PATH="
for /f "usebackq tokens=*" %%i in (`"%ProgramFiles(x86)%\Microsoft Visual Studio\Installer\vswhere.exe" -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath`) do set "VS_PATH=%%i"
if not defined VS_PATH (
  echo Visual Studio x64 build tools not found
  exit /b 1
)
call "%VS_PATH%\VC\Auxiliary\Build\vcvars64.bat"
if errorlevel 1 exit /b 1

rem Resolve the installed compiler once, outside the timed build and doctor probes.
set "RUST_BIN="
for /f "delims=" %%i in ('rustup which rustc') do set "RUST_BIN=%%~dpi"
if not defined RUST_BIN exit /b 1
set "PATH=%RUST_BIN%;%PATH%"
where rustc
rustc -vV
if errorlevel 1 exit /b 1
where link.exe
python "%~dp0windows_rust_probe.py"
exit /b %errorlevel%
