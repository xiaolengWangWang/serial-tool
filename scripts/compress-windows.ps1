# 从已校验的 Windows ZIP 生成完整 7z 包，以及只含主程序的 ZIP / 7z 包。
# EXE 内容保持不变；使用原生 7-Zip CLI，避免 Windows bsdtar/libarchive 崩溃。
# 示例：powershell -File scripts/compress-windows.ps1 -SourceArchive build/CommBox-<版本>-Windows-x64.zip
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$SourceArchive,
    [string]$OutputDirectory,
    [ValidateRange(0,9)][int]$CompressionLevel = 9,
    [string]$SevenZipPath
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$source = (Resolve-Path -LiteralPath $SourceArchive).Path
if ([IO.Path]::GetExtension($source) -ne '.zip') { throw 'SourceArchive must be a ZIP file' }
if (!$OutputDirectory) { $OutputDirectory = Split-Path -Parent $source }
$output = [IO.Path]::GetFullPath($OutputDirectory)
New-Item -ItemType Directory -Force -Path $output | Out-Null
if (-not $SevenZipPath) {
    $sevenZipCommand = Get-Command 7z.exe -ErrorAction SilentlyContinue
    if ($sevenZipCommand) { $SevenZipPath = $sevenZipCommand.Source }
}
if (-not $SevenZipPath) {
    foreach ($candidate in @('C:\Program Files\7-Zip\7z.exe', 'C:\Program Files (x86)\7-Zip\7z.exe')) {
        if (Test-Path -LiteralPath $candidate) { $SevenZipPath = $candidate; break }
    }
}
if (-not $SevenZipPath -or -not (Test-Path -LiteralPath $SevenZipPath)) {
    throw '7-Zip CLI was not found. Install 7-Zip and ensure 7z.exe is available.'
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

function New-SevenZipProcess {
    param([string[]]$Arguments, [bool]$RedirectInput = $false, [bool]$RedirectOutput = $true)
    $psi = New-Object Diagnostics.ProcessStartInfo
    $psi.FileName = $SevenZipPath
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardInput = $RedirectInput
    $psi.RedirectStandardOutput = $RedirectOutput
    $psi.RedirectStandardError = $true
    # 7-Zip is explicitly asked for UTF-8 listing output below; decode it as UTF-8.
    if ($RedirectOutput) { $psi.StandardOutputEncoding = New-Object Text.UTF8Encoding($false) }
    foreach ($argument in $Arguments) { [void]$psi.ArgumentList.Add($argument) }
    $process = New-Object Diagnostics.Process
    $process.StartInfo = $psi
    if (-not $process.Start()) { throw ('Cannot start 7-Zip: ' + $SevenZipPath) }
    return $process
}

function Add-SevenZipEntryFromZip {
    param([string]$ArchivePath, [IO.Compression.ZipArchiveEntry]$Entry)
    # Feed each original ZIP entry directly to 7-Zip stdin. This keeps documentation
    # plaintext out of the working directory (some local DLP agents rewrite .md/.txt).
    $arguments = @('a', '-t7z', ('-mx=' + $CompressionLevel), '-mmt=on', '-y', $ArchivePath, ('-si' + $Entry.FullName))
    $process = New-SevenZipProcess -Arguments $arguments -RedirectInput $true -RedirectOutput $true
    $stdoutTask = $process.StandardOutput.ReadToEndAsync()
    $stderrTask = $process.StandardError.ReadToEndAsync()
    $inputStream = $Entry.Open()
    try {
        $inputStream.CopyTo($process.StandardInput.BaseStream)
    } finally {
        $inputStream.Dispose()
        $process.StandardInput.Close()
    }
    $process.WaitForExit()
    $stdout = $stdoutTask.GetAwaiter().GetResult()
    $stderr = $stderrTask.GetAwaiter().GetResult()
    $exitCode = $process.ExitCode
    $process.Dispose()
    if ($exitCode -ne 0) {
        throw ("7-Zip add failed for {0} (exit {1}): {2}" -f $Entry.FullName, $exitCode, $stderr.Trim())
    }
}

function Get-SevenZipEntryNames {
    param([string]$Path)
    $process = New-SevenZipProcess -Arguments @('l', '-slt', '-ba', '-sccUTF-8', $Path) -RedirectOutput $true
    $stdoutTask = $process.StandardOutput.ReadToEndAsync()
    $stderrTask = $process.StandardError.ReadToEndAsync()
    $process.WaitForExit()
    $stdout = $stdoutTask.GetAwaiter().GetResult()
    $stderr = $stderrTask.GetAwaiter().GetResult()
    $exitCode = $process.ExitCode
    $process.Dispose()
    if ($exitCode -ne 0) { throw ("Cannot list 7z archive {0}: {1}" -f $Path, $stderr.Trim()) }
    $archiveFullPath = [IO.Path]::GetFullPath($Path)
    return @($stdout -split '\r?\n' | Where-Object { $_ -match '^Path = ' } | ForEach-Object { $_.Substring(7) } | Where-Object {
        $_ -ne $archiveFullPath -and $_ -ne [IO.Path]::GetFileName($archiveFullPath)
    })
}

function Get-SevenZipEntryHash {
    param([string]$Path, [string]$Name)
    $process = New-SevenZipProcess -Arguments @('x', '-so', '-y', $Path, $Name) -RedirectOutput $true
    $stderrTask = $process.StandardError.ReadToEndAsync()
    try {
        $hash = Get-StreamHash $process.StandardOutput.BaseStream
        $process.WaitForExit()
        $stderr = $stderrTask.GetAwaiter().GetResult()
        if ($process.ExitCode -ne 0) { throw ("7-Zip extraction failed for {0}: {1}" -f $Name, $stderr.Trim()) }
        return $hash
    } finally {
        $process.Dispose()
    }
}

function Test-SevenZip {
    param([string]$Path, [hashtable]$ExpectedHashes)
    $names = @(Get-SevenZipEntryNames -Path $Path)
    if ($names.Count -ne $ExpectedHashes.Count) {
        throw ("Archive entry count mismatch: {0}; expected {1}, actual {2}" -f $Path, $ExpectedHashes.Count, $names.Count)
    }
    foreach ($name in $names) {
        if (-not $ExpectedHashes.ContainsKey($name)) { throw ('Unexpected archive entry: ' + $name) }
    }
    foreach ($name in $ExpectedHashes.Keys) {
        $hash = Get-SevenZipEntryHash -Path $Path -Name $name
        if ($hash -ne $ExpectedHashes[$name]) { throw ('Extracted SHA256 mismatch: ' + $name) }
    }
}

function New-VerifiedSevenZip {
    param([string]$InputZip, [string]$Destination, [hashtable]$ExpectedHashes)
    if (Test-Path -LiteralPath $Destination) { Remove-Item -LiteralPath $Destination -Force }
    $archive = [IO.Compression.ZipFile]::OpenRead($InputZip)
    try {
        foreach ($name in ($ExpectedHashes.Keys | Sort-Object)) {
            $entry = $archive.GetEntry($name)
            if (-not $entry) { throw ('Source ZIP entry missing: ' + $name) }
            Add-SevenZipEntryFromZip -ArchivePath $Destination -Entry $entry
        }
    } finally { $archive.Dispose() }
    Test-SevenZip -Path $Destination -ExpectedHashes $ExpectedHashes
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

# Native 7-Zip writes entries from memory streams; bsdtar on the hosted Windows
# runner crashes with STATUS_ACCESS_VIOLATION (0xC0000005) on ZIP -> 7z conversion.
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
