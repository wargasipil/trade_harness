#!/usr/bin/env pwsh
# Vet, test, build the web app (web/dist), then bin/trade_harness.exe (Windows) and bin/trade_harness (Linux).
$ErrorActionPreference = "Stop"

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Push-Location $root
try {
    $version = Get-Date -Format "yyyy.MM.dd-HHmm"

    Write-Host "vet..."
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }

    Write-Host "test..."
    go test -timeout 15m ./...
    if ($LASTEXITCODE -ne 0) { throw "go test failed" }

    # The web app (web/, npm): typecheck, unit tests and build into web/dist,
    # which the binary then embeds. Skipped with a note when npm is missing,
    # or with $env:SKIP_WEB = "1"; the binary then embeds whatever web/dist
    # holds (or the placeholder page when there is none).
    if ($env:SKIP_WEB -eq "1") {
        Write-Host "web: skipped (SKIP_WEB=1)"
    } elseif (Get-Command npm -ErrorAction SilentlyContinue) {
        Write-Host "web..."
        Push-Location web
        try {
            if (-not (Test-Path "node_modules")) { npm ci; if ($LASTEXITCODE -ne 0) { throw "npm ci failed" } }
            npm test
            if ($LASTEXITCODE -ne 0) { throw "web tests failed" }
            npm run build
            if ($LASTEXITCODE -ne 0) { throw "web build failed" }
        }
        finally { Pop-Location }
    } else {
        Write-Host "web: npm not found; building without a new web/dist (docs/ui.md)"
    }

    New-Item -ItemType Directory -Force -Path "bin" | Out-Null
    $ldflags = "-X main.version=$version"
    # Embed the built web app when there is one (web/dist, phase 6); without
    # it the binary embeds the placeholder page (docs/api.md, "Web app").
    $tags = ""
    if (Test-Path "web/dist/index.html") { $tags = "webdist"; Write-Host "embedding web/dist" }
    # No cgo is needed, and with it on the Linux build would look for a Linux C compiler.
    $env:CGO_ENABLED = "0"

    Write-Host "build windows/amd64..."
    $env:GOOS = "windows"; $env:GOARCH = "amd64"
    go build -tags "$tags" -ldflags $ldflags -o bin/trade_harness.exe ./cmd/trade_harness
    if ($LASTEXITCODE -ne 0) { throw "windows build failed" }

    Write-Host "build linux/amd64..."
    $env:GOOS = "linux"; $env:GOARCH = "amd64"
    go build -tags "$tags" -ldflags $ldflags -o bin/trade_harness ./cmd/trade_harness
    if ($LASTEXITCODE -ne 0) { throw "linux build failed" }

    Write-Host "built bin/trade_harness.exe and bin/trade_harness ($version)"
}
finally {
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}
