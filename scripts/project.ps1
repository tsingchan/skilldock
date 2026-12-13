param(
    [ValidateSet('dev', 'check', 'test', 'build', 'package')]
    [string]$Mode = 'build'
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true

function New-SkillDockWindowsPackage([string]$Binary, [string]$Version) {
    $licenses = [ordered]@{
        'Go' = Join-Path (go env GOROOT) 'LICENSE'
        'skills 1.10.1 (agent paths)' = 'docs/skills-LICENSE.txt'
    }
    $modules = go list -tags production -deps -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}}{{end}}{{end}}' . | Sort-Object -Unique
    foreach ($module in $modules) {
        if (-not $module) { continue }
        $root = go list -m -f '{{.Dir}}' $module
        $file = Get-ChildItem -LiteralPath $root -File -Filter 'LICENSE*' | Select-Object -First 1
        if (-not $file) { throw "Missing license for $module" }
        $licenses[$module] = $file.FullName
        $notice = Join-Path $root 'NOTICE'
        if (Test-Path -LiteralPath $notice) { $licenses["$module NOTICE"] = $notice }
    }
    foreach ($name in 'react','react-dom','scheduler','lucide-react') {
        $licenses[$name] = "frontend/node_modules/$name/LICENSE"
    }
    $notices = foreach ($entry in $licenses.GetEnumerator()) {
        $entry.Key
        Get-Content -LiteralPath $entry.Value -Raw -Encoding utf8
    }
    $archive = Join-Path (Resolve-Path dist).Path "SkillDock-$Version-windows-amd64.zip"
    $tmp = "$archive.$([guid]::NewGuid().ToString('N')).tmp"
    try {
        $zip = [IO.Compression.ZipFile]::Open($tmp, 'Create')
        try {
            [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, (Resolve-Path $Binary).Path, 'SkillDock.exe') | Out-Null
            foreach ($file in 'LICENSE','README.md','README.zh-CN.md','THIRD_PARTY_NOTICES.md',
                'SECURITY.md','CONTRIBUTING.md','CODE_OF_CONDUCT.md','CHANGELOG.md',
                'frontend/public/assets/skilldock.png','docs/development.md','docs/privacy.md',
                'docs/images/overview.png','docs/images/diff.png','docs/images/activity.png',
                'docs/lucide-LICENSE.txt','docs/skills-LICENSE.txt') {
                [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, (Resolve-Path -LiteralPath $file).Path, $file) | Out-Null
            }
            $writer = [IO.StreamWriter]::new($zip.CreateEntry('THIRD-PARTY-LICENSES.txt').Open())
            try { $writer.Write($notices -join [Environment]::NewLine) } finally { $writer.Dispose() }
        } finally { $zip.Dispose() }
        [IO.File]::Move($tmp, $archive, $true)
        Write-Output $archive
    } finally {
        if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp }
    }
}

Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
try {
    $version = (Get-Content -LiteralPath frontend/package.json -Raw | ConvertFrom-Json).version
    $manifest = [xml](Get-Content -LiteralPath skilldock.manifest -Raw)
    if ($manifest.assembly.assemblyIdentity.version -ne "$version.0" -or
        -not (Get-Content -LiteralPath main.go -Raw).Contains('const version = "' + $version + '"')) {
        throw 'Please align main.go, skilldock.manifest and frontend/package.json versions.'
    }
    npm --prefix frontend run build
    switch ($Mode) {
        'dev' { go run . }
        'check' { go vet ./... }
        'test' { go test ./... }
        { $_ -in 'build','package' } {
            go generate ./...
            New-Item -ItemType Directory -Force -Path dist | Out-Null
            $binary = "dist/SkillDock-$version.exe"
            go build -trimpath -tags production -ldflags '-s -w -H=windowsgui' -o $binary .
            if ($Mode -eq 'package') { New-SkillDockWindowsPackage -Binary $binary -Version $version }
        }
    }
} finally {
    Pop-Location
}
