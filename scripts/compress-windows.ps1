# 从已校验的 Windows ZIP 生成完整 7z 包，以及只含主程序的 ZIP / 7z 包。
# EXE 内容保持不变；需要 Windows 自带的 bsdtar（支持 7zip / LZMA2）。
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
# 7z is an optional convenience format. The verified ZIP packages remain the release fallback.
# Prefer Windows bsdtar; if it is unavailable or incompatible, continue with ZIP only.
$tar = $null
try {
    $systemTar = Join-Path $env:SystemRoot 'System32\tar.exe'
    if (Test-Path -LiteralPath $systemTar) {
        $candidateTar = $systemTar
    } else {
        $candidateTar = (Get-Command tar.exe -ErrorAction Stop).Source
    }
    $tarVersion = (& $candidateTar --version 2>&1 | Out-String).Trim()
    if ($LASTEXITCODE -eq 0 -and $tarVersion -match 'bsdtar') {
        $tar = $candidateTar
        Write-Output ('Using optional 7z archive tool: ' + $tar + ' (' + $tarVersion + ')')
    } else {
        Write-Warning ('7z unavailable; keeping ZIP packages: ' + $candidateTar + ' (' + $tarVersion + ')')
    }
} catch {
    Write-Warning ('7z unavailable; keeping ZIP packages: ' + $_.Exception.Message)
}
$baseName = [IO.Path]::GetFileNameWithoutExtension($source)
$full7z = Join-Path $output ($baseName + '.7z')
$guiZip = Join-Path $output ($baseName + '-GUI.zip')
$gui7z = Join-Path $output ($baseName + '-GUI.7z')
$guiNames = @('CommBox.exe', 'README-Windows.txt', 'VirtualCOM使用说明.md', 'CommBox使用手册.md')
$expectedNames = @('CommBox.exe', 'CommBox-CLI.exe', 'VirtualCOM-GUI.exe', 'VirtualCOM.exe', 'README-Windows.txt', 'VirtualCOM使用说明.md', 'CommBox使用手册.md', 'SHA256SUMS.txt')

function Get-StreamHash {
    param([IO.Stream]$Stream)
    $sha = [Security.Cryptography.SHA256]::Create()
    try { [BitConverter]::ToString($sha.ComputeHash($Stream)).Replace('-', '').ToLowerInvariant() }
    finally { $sha.Dispose() }
}

function Test-SevenZip {
    param([string]$Path, [hashtable]$ExpectedHashes)
    $listing = New-Object Diagnostics.ProcessStartInfo
    $listing.FileName = $tar
    $listing.Arguments = '-tf "' + $Path + '"'
    $listing.UseShellExecute = $false
    $listing.CreateNoWindow = $true
    $listing.RedirectStandardOutput = $true
    # Windows bsdtar 的重定向列表使用系统 ANSI 编码，与控制台编码无关。
    $ansi = [Text.Encoding]::GetEncoding([Globalization.CultureInfo]::CurrentCulture.TextInfo.ANSICodePage)
    $listing.StandardOutputEncoding = $ansi
    $process = [Diagnostics.Process]::Start($listing)
    try {
        $names = @($process.StandardOutput.ReadToEnd() -split '\r?\n' | Where-Object { $_ })
        $process.WaitForExit()
        if ($process.ExitCode -ne 0) { throw ('Cannot list archive: ' + $Path) }
    } finally { $process.Dispose() }
    if ($names.Count -ne $ExpectedHashes.Count) { throw ('Archive entry count mismatch: ' + $Path) }
    # 英文系统（如 CI）的 ANSI 代码页没有中文，bsdtar 列出的中文字符变成 ?。预期文件名做同样的转换再对照，
    # 解压时 ? 作为通配符仍匹配原文件。中文系统上转换前后不变。
    $byListed = @{}
    foreach ($expectedName in $ExpectedHashes.Keys) { $byListed[$ansi.GetString($ansi.GetBytes($expectedName))] = $expectedName }
    if ($byListed.Count -ne $ExpectedHashes.Count) { throw ('Archive entry names collide in the ANSI code page: ' + $Path) }
    foreach ($name in $names) {
        if (!$byListed.ContainsKey($name)) { throw ('Unexpected archive entry: ' + $name) }
        $expectedHash = $ExpectedHashes[$byListed[$name]]
        # 二进制 stdout 直接进入 SHA256，不经过 PowerShell 文本管道或落盘解压。
        $psi = New-Object Diagnostics.ProcessStartInfo
        $psi.FileName = $tar
        $psi.Arguments = '-xOf "' + $Path + '" "' + $name + '"'
        $psi.UseShellExecute = $false
        $psi.CreateNoWindow = $true
        $psi.RedirectStandardOutput = $true
        $process = [Diagnostics.Process]::Start($psi)
        try {
            $hash = Get-StreamHash $process.StandardOutput.BaseStream
            $process.WaitForExit()
            if ($process.ExitCode -ne 0 -or $hash -ne $expectedHash) {
                throw ('Extracted SHA256 mismatch: ' + $name)
            }
        } finally { $process.Dispose() }
    }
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
        $packageNote = "CommBox 主程序包`r`n`r`n运行 CommBox.exe；虚拟串口管理和离线使用手册均已内置。`r`n本包不包含 CommBox-CLI.exe、VirtualCOM.exe 或 VirtualCOM-GUI.exe。`r`n需要命令行或独立 VirtualCOM 工具时，请下载完整 Windows 包。`r`n7z 与 ZIP 仅压缩方式不同，程序文件与原发布包一致。`r`n"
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

# @archive 将 ZIP 内的文件直接转封装为 7z，无需解压到磁盘。
# 7z 失败只降级为 ZIP，不得阻断 Windows 正式包构建。
if ($tar) {
    try {
        $fullOutput = & $tar -c --format 7zip --options '7zip:compression=lzma2,7zip:compression-level=9' -f $full7z ('@' + $source) 2>&1
        $fullExit = $LASTEXITCODE
        if ($fullOutput) { $fullOutput | Write-Output }
        if ($fullExit -ne 0) { throw ('exit ' + $fullExit + ': ' + ($fullOutput -join '; ')) }
        Test-SevenZip -Path $full7z -ExpectedHashes $fullHashes
        Write-Output ('Full 7z verified: ' + $full7z)
    } catch {
        Write-Warning ('Full 7z packaging failed; ZIP fallback retained (' + $_.Exception.Message + ')')
        if (Test-Path -LiteralPath $full7z) { Remove-Item -LiteralPath $full7z -Force }
    }

    try {
        $guiOutput = & $tar -c --format 7zip --options '7zip:compression=lzma2,7zip:compression-level=9' -f $gui7z ('@' + $guiZip) 2>&1
        $guiExit = $LASTEXITCODE
        if ($guiOutput) { $guiOutput | Write-Output }
        if ($guiExit -ne 0) { throw ('exit ' + $guiExit + ': ' + ($guiOutput -join '; ')) }
        Test-SevenZip -Path $gui7z -ExpectedHashes $guiHashes
        Write-Output ('GUI 7z verified: ' + $gui7z)
    } catch {
        Write-Warning ('GUI 7z packaging failed; GUI ZIP fallback retained (' + $_.Exception.Message + ')')
        if (Test-Path -LiteralPath $gui7z) { Remove-Item -LiteralPath $gui7z -Force }
    }
} else {
    Write-Warning '7z packaging skipped; complete ZIP and GUI ZIP are the supported fallback packages.'
}

$packedGui = [IO.Compression.ZipFile]::OpenRead($guiZip)
try {
    if ($packedGui.Entries.Count -ne $guiHashes.Count) { throw 'GUI ZIP entry count mismatch' }
    foreach ($entry in $packedGui.Entries) {
        $stream = $entry.Open()
        try { $hash = Get-StreamHash $stream } finally { $stream.Dispose() }
        if ($hash -ne $guiHashes[$entry.FullName]) { throw ('GUI ZIP checksum mismatch: ' + $entry.FullName) }
    }
} finally { $packedGui.Dispose() }

$packagePaths = @($source, $guiZip, $full7z, $gui7z) | Where-Object { Test-Path -LiteralPath $_ -PathType Leaf }
foreach ($path in $packagePaths) {
    [pscustomobject]@{
        Path = $path
        Bytes = (Get-Item -LiteralPath $path).Length
        MiB = [math]::Round((Get-Item -LiteralPath $path).Length / 1MB, 2)
        SHA256 = (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant()
    }
}

# Native 7z commands may return a non-zero code even though the optional failure was handled.
# Reset the process result only after mandatory ZIP creation and SHA256 verification succeeded.
$global:LASTEXITCODE = 0
exit 0
