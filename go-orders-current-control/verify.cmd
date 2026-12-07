@echo off
setlocal
cd /d "%~dp0"
if not defined TEST_DB_DSN (
  echo Set TEST_DB_DSN before starting this script.
  exit /b 1
)
set "REQUIRE_DB_TESTS=1"
go mod tidy || exit /b 1
go mod verify || exit /b 1
go test -count=1 -v ./... || exit /b 1
go test -count=1 -cover ./internal/service/... || exit /b 1
go vet ./... || exit /b 1
go build ./... || exit /b 1
if /i "%~1"=="race" (
  go test -count=1 -race ./... || exit /b 1
) else (
  echo Race detector not run. Use verify.cmd race or check CI.
)
echo Required local checks passed.
