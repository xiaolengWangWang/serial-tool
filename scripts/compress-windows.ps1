# 从已校验的 Windows ZIP 生成完整 7z 包，以及只含主程序的 ZIP / 7z 包。
# EXE 内容保持不变；需要 Windows 自带的 bsdtar（支持 7zip / LZMA2）。
# 示例：powershell -File scripts/compress-windows.ps1 -SourceArchive build/CommBox-<版本>-Windows-x64.zip
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$SourceArchive,
    [string]$OutputDirectory,
    [ValidateRange(0,9)][int]$CompressionLevel = 9
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$source = (Resolve-Path -LiteralPath $SourceArchive).Path
if ([IO.Path]::GetExtension($source) -ne '.zip') { throw 'SourceArchive must be a ZIP file' }
if (!$OutputDirectory) { $OutputDirectory = Split-Path -Parent $source }
$output = [IO.Path]::GetFullPath($OutputDirectory)
New-Item -ItemType Directory -Force -Path $output | Out-Null
$tar = (Get-Command tar.exe -ErrorAction Stop).Source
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

$packedGui = [IO.Compression.ZipFile]::OpenRead($guiZip)
try {
    if ($packedGui.Entries.Count -ne $guiHashes.Count) { throw 'GUI ZIP entry count mismatch' }
    foreach ($entry in $packedGui.Entries) {
        $stream = $entry.Open()
        try { $hash = Get-StreamHash $stream } finally { $stream.Dispose() }
        if ($hash -ne $guiHashes[$entry.FullName]) { throw ('GUI ZIP checksum mismatch: ' + $entry.FullName) }
    }
} finally { $packedGui.Dispose() }

# @archive 直接从 ZIP 转封装，不把文档解压到本地磁盘。
# 默认使用历史发版已成功的等级 9；可选快速等级失败时回退。
function New-VerifiedSevenZip {
    param([string]$InputZip, [string]$Destination, [hashtable]$ExpectedHashes)
    # PowerShell 7: explicitly handle native exit codes so fallback is not bypassed.
    $PSNativeCommandUseErrorActionPreference = $false
    $levels = @($CompressionLevel)
    if ($CompressionLevel -ne 9) { $levels += 9 }
    foreach ($level in $levels) {
        if (Test-Path -LiteralPath $Destination) {
            Remove-Item -LiteralPath $Destination -Force
        }
        $options = '7zip:compression=lzma2,7zip:compression-level=' + $level
        Write-Host ("7z: {0}; compression level {1}; tool {2}" -f $Destination, $level, $tar)
        & $tar -c --format 7zip --options $options -f $Destination ('@' + $InputZip)
        $exitCode = $LASTEXITCODE
        if ($exitCode -ne 0) {
            Write-Warning ("7z compression failed (level {0}, exit code {1}): {2}" -f $level, $exitCode, $Destination)
            continue
        }
        try {
            Test-SevenZip -Path $Destination -ExpectedHashes $ExpectedHashes
            return
        } catch {
            Write-Warning ("7z verification failed (level {0}): {1}" -f $level, $_.Exception.Message)
        }
    }
    if (Test-Path -LiteralPath $Destination) {
        Remove-Item -LiteralPath $Destination -Force
    }
    throw ("7z compression or integrity verification failed: " + $Destination)
}

New-VerifiedSevenZip -InputZip $source -Destination $full7z -ExpectedHashes $fullHashes
New-VerifiedSevenZip -InputZip $guiZip -Destination $gui7z -ExpectedHashes $guiHashes

foreach ($path in @($source, $full7z, $guiZip, $gui7z)) {
    [pscustomobject]@{
        Path = $path
        Bytes = (Get-Item -LiteralPath $path).Length
        MiB = [math]::Round((Get-Item -LiteralPath $path).Length / 1MB, 2)
        SHA256 = (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant()
    }
}
