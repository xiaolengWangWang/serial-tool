# 从已校验的 Windows ZIP 生成完整 7z 包，以及只含主程序的 ZIP / 7z 包。
# EXE 内容保持不变；Windows ZIP 为唯一交付压缩格式。
# 示例：powershell -File scripts/compress-windows.ps1 -SourceArchive build/CommBox-<版本>-Windows-x64.zip
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$SourceArchive,
    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$source = (Resolve-Path -LiteralPath $SourceArchive).Path
if ([IO.Path]::GetExtension($source) -ne '.zip') { throw 'SourceArchive must be a ZIP file' }
if (!$OutputDirectory) { $OutputDirectory = Split-Path -Parent $source }
$output = [IO.Path]::GetFullPath($OutputDirectory)
New-Item -ItemType Directory -Force -Path $output | Out-Null
# ZIP is the supported Windows delivery format. Do not invoke tar/7z here.
$baseName = [IO.Path]::GetFileNameWithoutExtension($source)

$guiZip = Join-Path $output ($baseName + '-GUI.zip')

$guiNames = @('CommBox.exe', 'README-Windows.txt', 'VirtualCOM使用说明.md', 'CommBox使用手册.md')
$expectedNames = @('CommBox.exe', 'CommBox-CLI.exe', 'VirtualCOM-GUI.exe', 'VirtualCOM.exe', 'README-Windows.txt', 'VirtualCOM使用说明.md', 'CommBox使用手册.md', 'SHA256SUMS.txt')

function Get-StreamHash {
    param([IO.Stream]$Stream)
    $sha = [Security.Cryptography.SHA256]::Create()
    try { [BitConverter]::ToString($sha.ComputeHash($Stream)).Replace('-', '').ToLowerInvariant() }
    finally { $sha.Dispose() }
}

$archive = [IO.Compression.ZipFile]::OpenRead($source)
$fullHashes = @{}
$guiHashes = @{}
try {
    if ($archive.Entries.Count -ne $expectedNames.Count) { throw 'Unexpected source ZIP entry count' }
    foreach ($entry in $archive.Entries) {
        if ($expectedNames -notcontains $entry.FullName -or $fullHashes.ContainsKey($entry.FullName)) {
            throw ('Unexpected or duplicate source entry: ' + $entry.FullName)
        }
        $stream = $entry.Open()
        try { $fullHashes[$entry.FullName] = Get-StreamHash $stream }
        finally { $stream.Dispose() }
        if ($entry.FullName -match '\.(md|txt)$') {
            $reader = New-Object IO.StreamReader($entry.Open(), [Text.Encoding]::UTF8)
            try { $text = $reader.ReadToEnd() } finally { $reader.Dispose() }
            if ($text.Contains('E-SafeNet')) { throw ('Encrypted document in source ZIP: ' + $entry.FullName) }
        }
    }
    $reader = New-Object IO.StreamReader($archive.GetEntry('SHA256SUMS.txt').Open(), [Text.Encoding]::UTF8)
    try { $manifest = $reader.ReadToEnd() } finally { $reader.Dispose() }
    $declared = @{}
    foreach ($line in ($manifest -split '\r?\n')) {
        if (!$line.Trim()) { continue }
        if ($line -notmatch '^([0-9a-fA-F]{64})  (.+)$') { throw 'Invalid SHA256SUMS line' }
        $name = $matches[2]
        if ($name -eq 'SHA256SUMS.txt' -or $declared.ContainsKey($name) -or !$fullHashes.ContainsKey($name)) {
            throw ('Unexpected checksum entry: ' + $name)
        }
        $declared[$name] = $matches[1].ToLowerInvariant()
        if ($declared[$name] -ne $fullHashes[$name]) { throw ('Source ZIP checksum mismatch: ' + $name) }
    }
    if ($declared.Count -ne $expectedNames.Count - 1) { throw 'Incomplete source SHA256SUMS' }

    # 只从 ZIP 的内存流复制，避免本机 DLP 将临时 .md/.txt 落盘为密文。
    $targetFile = [IO.File]::Open($guiZip, [IO.FileMode]::Create)
    $target = New-Object IO.Compression.ZipArchive($targetFile, [IO.Compression.ZipArchiveMode]::Create)
    try {
        foreach ($name in $guiNames) {
            $original = $archive.GetEntry($name)
            $entry = $target.CreateEntry($name, [IO.Compression.CompressionLevel]::Optimal)
            $entry.LastWriteTime = $original.LastWriteTime
            $inputStream, $outputStream = $original.Open(), $entry.Open()
            try { $inputStream.CopyTo($outputStream) } finally { $inputStream.Dispose(); $outputStream.Dispose() }
            $guiHashes[$name] = $fullHashes[$name]
        }
        $packageNote = "CommBox 主程序包`r`n`r`n运行 CommBox.exe；虚拟串口管理和离线使用手册均已内置。`r`n本包不包含 CommBox-CLI.exe、VirtualCOM.exe 或 VirtualCOM-GUI.exe。`r`n需要命令行或独立 VirtualCOM 工具时，请下载完整 Windows 包。`r`nZIP 为本版本唯一交付压缩格式。`r`n"
        $bytes = [Text.Encoding]::UTF8.GetBytes($packageNote)
        $entry = $target.CreateEntry('PACKAGE-GUI.txt', [IO.Compression.CompressionLevel]::Optimal)
        $stream = $entry.Open()
        try { $stream.Write($bytes, 0, $bytes.Length) } finally { $stream.Dispose() }
        $memory = New-Object IO.MemoryStream(, $bytes)
        try { $guiHashes['PACKAGE-GUI.txt'] = Get-StreamHash $memory } finally { $memory.Dispose() }
        $sums = ((@($guiNames) + 'PACKAGE-GUI.txt' | ForEach-Object { $guiHashes[$_] + '  ' + $_ }) -join "`n") + "`n"
        $bytes = [Text.Encoding]::UTF8.GetBytes($sums)
        $entry = $target.CreateEntry('SHA256SUMS.txt', [IO.Compression.CompressionLevel]::Optimal)
        $stream = $entry.Open()
        try { $stream.Write($bytes, 0, $bytes.Length) } finally { $stream.Dispose() }
        $memory = New-Object IO.MemoryStream(, $bytes)
        try { $guiHashes['SHA256SUMS.txt'] = Get-StreamHash $memory } finally { $memory.Dispose() }
    } finally { $target.Dispose(); $targetFile.Dispose() }
} finally { $archive.Dispose() }

# ZIP is the release format. 7z is intentionally not generated.
Write-Output '7z packaging skipped; verified full ZIP and GUI ZIP are the release packages.'

$packedGui = [IO.Compression.ZipFile]::OpenRead($guiZip)
try {
    if ($packedGui.Entries.Count -ne $guiHashes.Count) { throw 'GUI ZIP entry count mismatch' }
    foreach ($entry in $packedGui.Entries) {
        $stream = $entry.Open()
        try { $hash = Get-StreamHash $stream } finally { $stream.Dispose() }
        if ($hash -ne $guiHashes[$entry.FullName]) { throw ('GUI ZIP checksum mismatch: ' + $entry.FullName) }
    }
} finally { $packedGui.Dispose() }

$packagePaths = @($source, $guiZip) | Where-Object { Test-Path -LiteralPath $_ -PathType Leaf }
foreach ($path in $packagePaths) {
    [pscustomobject]@{
        Path = $path
        Bytes = (Get-Item -LiteralPath $path).Length
        MiB = [math]::Round((Get-Item -LiteralPath $path).Length / 1MB, 2)
        SHA256 = (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant()
    }
}

# Report success only after mandatory ZIP creation and SHA256 verification completed.
# Reset the process result only after mandatory ZIP creation and SHA256 verification succeeded.
$global:LASTEXITCODE = 0
exit 0
