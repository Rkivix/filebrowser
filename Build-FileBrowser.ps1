#requires -Version 7.0
param([switch]$Deploy)

$ErrorActionPreference = 'Stop'
$repo = $PSScriptRoot
$bin = Join-Path $repo 'bin'
[void][IO.Directory]::CreateDirectory($bin)
$output = Join-Path $bin 'filebrowser.exe'
$share = '\\Doug-Server\Tools\FileBrowser'
$oldPath = $env:Path
$oldCgo = $env:CGO_ENABLED
Push-Location -LiteralPath $repo
try {
    $goBin = Join-Path $env:ProgramFiles 'Go\bin'
    $nodeBin = Join-Path $env:ProgramFiles 'nodejs'
    foreach ($tool in "$goBin\go.exe", "$nodeBin\node.exe", "$nodeBin\npm.cmd") {
        if (!(Test-Path -LiteralPath $tool -PathType Leaf)) { throw "Missing build tool $tool" }
    }
    $env:Path = "$goBin;$nodeBin;$oldPath"
    $env:CGO_ENABLED = '0'
    $rev = git rev-parse --short=9 HEAD
    if ($LASTEXITCODE) { throw 'Could not read Git revision' }
    if (git status --porcelain -- frontend backend) { $rev += '-local' }

    Set-Location frontend
    if (!(Test-Path node_modules)) {
        npm.cmd ci
        if ($LASTEXITCODE) { throw 'Dependency installation failed' }
    }
    npm.cmd test
    if ($LASTEXITCODE) { throw 'Frontend tests failed' }
    npm.cmd run build
    if ($LASTEXITCODE) { throw 'Frontend build failed' }

    # Embed only current bundles. Keep the previous generated files outside the checkout.
    Set-Location ..\backend
    $dist = Join-Path $repo 'backend\internal\web\dist'
    $oldDist = Join-Path $env:TEMP ("fb-dist-" + [guid]::NewGuid())
    if ((Resolve-Path -LiteralPath $dist).Path -ne $dist -or (Get-Item $dist).LinkType) {
        throw 'Unexpected embed directory'
    }
    Move-Item -LiteralPath $dist -Destination $oldDist
    try {
        Copy-Item -LiteralPath ..\frontend\dist -Destination $dist -Recurse
        Copy-Item -LiteralPath "$oldDist\.gitkeep" -Destination $dist
        $pkg = 'github.com/gtsteffaniak/filebrowser/backend/internal/version'
        go build -tags analytics -ldflags "-s -w -X $pkg.CommitSHA=$rev -X $pkg.Version=v2.2.1-beta-dav-direct" -o $output .
        if ($LASTEXITCODE) { throw 'Go build failed' }
    } finally {
        if (Test-Path -LiteralPath $dist) {
            if ((Resolve-Path -LiteralPath $dist).Path -ne "$repo\backend\internal\web\dist" -or (Get-Item $dist).LinkType) {
                throw "Unexpected build directory. Original files are in $oldDist"
            }
            Remove-Item -LiteralPath $dist -Recurse -Force
        }
        Move-Item -LiteralPath $oldDist -Destination $dist
    }
} finally {
    Pop-Location
    $env:Path = $oldPath
    $env:CGO_ENABLED = $oldCgo
}
Write-Host "Built $output ($rev)"
if (!$Deploy) { return }

$hash = (Get-FileHash -LiteralPath $output).Hash
$stageName = "filebrowser-$([guid]::NewGuid()).stage"
Copy-Item -LiteralPath $output -Destination "$share\$stageName"
Invoke-Command -ComputerName Doug-Server -ArgumentList $stageName,$hash -ScriptBlock {
    param($stageName,$hash)
    $ErrorActionPreference = 'Stop'
    $root = 'C:\Tools\FileBrowser'
    $stage = Join-Path $root $stageName
    $exe = Join-Path $root 'filebrowser.exe'
    $service = 'FileBrowserQuantum'
    function Wait-FileBrowserReady {
        $deadline = (Get-Date).AddSeconds(60)
        do {
            try {
                $health = Invoke-WebRequest -UseBasicParsing -Uri 'http://127.0.0.1:3923/health' -TimeoutSec 4
                if ($health.StatusCode -eq 200) { return }
            } catch { }
            Start-Sleep -Milliseconds 800
        } while ((Get-Date) -lt $deadline)
        throw 'FileBrowser health check timed out'
    }

    if ((Get-FileHash -LiteralPath $stage).Hash -ne $hash) { throw 'Staging checksum mismatch' }
    $backup = New-Item -ItemType Directory -Path "$root\backup-$(Get-Date -Format yyyyMMdd-HHmmss)"
    Copy-Item -LiteralPath $exe -Destination $backup.FullName
    Write-Output "Backup saved in $($backup.FullName)"
    Stop-Service -Name $service
    try {
        Copy-Item -LiteralPath $stage -Destination $exe -Force
        if ((Get-FileHash -LiteralPath $exe).Hash -ne $hash) { throw 'Installed checksum mismatch' }
        Start-Service -Name $service
        Wait-FileBrowserReady
    } catch {
        Stop-Service -Name $service
        Copy-Item -LiteralPath "$($backup.FullName)\filebrowser.exe" -Destination $exe -Force
        Start-Service -Name $service
        Wait-FileBrowserReady
        throw
    }
    Remove-Item -LiteralPath $stage
    Write-Output 'FileBrowserQuantum is healthy.'
}
