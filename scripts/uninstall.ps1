# veri official uninstaller for Windows (PowerShell 5.1 and PowerShell 7+).
#
# Usage:
#   irm https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.ps1 | iex
#   & ([scriptblock]::Create((irm https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.ps1))) -DryRun
#   & ([scriptblock]::Create((irm https://raw.githubusercontent.com/maybk/veri/main/scripts/uninstall.ps1))) -Purge
#
# Environment variables:
#   VERI_INSTALL_DIR     Target directory containing veri.exe (default: %LOCALAPPDATA%\veri\bin)
#   VERI_PURGE           Set to 1/true/yes to also remove %USERPROFILE%\.config\veri and %LOCALAPPDATA%\veri\cache
#   VERI_DRY_RUN         Set to 1/true/yes to preview actions without modifying files or registry

param(
    [string]$InstallDir = "",
    [switch]$Purge,
    [switch]$DryRun,
    [switch]$Help
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$Repo = "maybk/veri"
$AppName = "veri"
$Binary = "veri.exe"
$NPMPackage = "@maybk/veri"
$NPMPackageRelPath = "node_modules\" + $NPMPackage.Replace("/", "\")
$WinGetId = "maybk.Veri"
$InvokedAsFile = -not [string]::IsNullOrWhiteSpace($MyInvocation.PSCommandPath)

function Test-Truthy([string]$Raw) {
    if ([string]::IsNullOrWhiteSpace($Raw)) {
        return $false
    }
    switch ($Raw.Trim().ToLowerInvariant()) {
        "1"    { return $true }
        "true" { return $true }
        "yes"  { return $true }
        "on"   { return $true }
        default { return $false }
    }
}

function Show-Usage {
    Write-Host @"
veri uninstaller (Windows PowerShell)

Usage: uninstall.ps1 [-InstallDir <dir>] [-Purge] [-DryRun] [-Help]

Options:
  -InstallDir <dir>  Directory containing veri.exe (default: %LOCALAPPDATA%\veri\bin)
  -Purge             Also remove local config, encrypted keys (%USERPROFILE%\.config\veri), and cache (%LOCALAPPDATA%\veri\cache)
  -DryRun            Show what would be removed without making changes
  -Help              Show this help message

Environment:
  VERI_INSTALL_DIR   Same as -InstallDir
  VERI_PURGE         Set to 1/true/yes for -Purge
  VERI_DRY_RUN       Set to 1/true/yes for -DryRun
"@
}

function Fail([string]$Message) {
    if ($InvokedAsFile) {
        Write-Error -Message $Message -ErrorAction Continue
        exit 1
    }
    throw $Message
}

if ($Help) {
    Show-Usage
    return
}

if ($PSBoundParameters.ContainsKey("InstallDir") -and [string]::IsNullOrWhiteSpace($InstallDir)) {
    Fail "-InstallDir must not be empty"
}

$ExplicitInstallDir = -not [string]::IsNullOrWhiteSpace($InstallDir)
if (-not $ExplicitInstallDir -and -not [string]::IsNullOrWhiteSpace($env:VERI_INSTALL_DIR)) {
    $InstallDir = $env:VERI_INSTALL_DIR
    $ExplicitInstallDir = $true
}
if (-not $Purge -and (Test-Truthy $env:VERI_PURGE)) {
    $Purge = $true
}
if (-not $DryRun -and (Test-Truthy $env:VERI_DRY_RUN)) {
    $DryRun = $true
}

function Normalize-PathForCompare([string]$RawPath) {
    if ([string]::IsNullOrWhiteSpace($RawPath)) {
        return ""
    }
    $clean = $RawPath.Trim().Trim('"')
    if ([string]::IsNullOrWhiteSpace($clean)) {
        return ""
    }
    $expanded = [Environment]::ExpandEnvironmentVariables($clean)
    try {
        $expanded = [System.IO.Path]::GetFullPath($expanded)
    } catch {
        # Keep expanded path for best-effort string comparison when path syntax is partial.
    }
    $slash = $expanded.Replace("\", "/").ToLowerInvariant()
    if ($slash -match '^[a-z]:/+$') {
        return $slash.Substring(0, 3)
    }
    while ($slash.Length -gt 1 -and $slash.EndsWith("/")) {
        $slash = $slash.TrimEnd("/")
    }
    if ($slash -match '^[a-z]:$') {
        return "$slash/"
    }
    return $slash
}

function Test-IsUnsafeRootDir([string]$DirPath) {
    $trimmed = $DirPath.Trim().Trim('"')
    if ([string]::IsNullOrWhiteSpace($trimmed)) {
        return $true
    }
    if ($trimmed -match '^[A-Za-z]:[/\\]*$' -or $trimmed -match '^[/\\]+$') {
        return $true
    }
    try {
        $expanded = [Environment]::ExpandEnvironmentVariables($trimmed)
        $full = [System.IO.Path]::GetFullPath($expanded)
        $root = [System.IO.Path]::GetPathRoot($full)
        if ($full.TrimEnd("\", "/").ToLowerInvariant() -eq $root.TrimEnd("\", "/").ToLowerInvariant()) {
            return $true
        }
    } catch {
        return $true
    }
    return $false
}

function Resolve-TargetLinkPath([string]$FilePath) {
    $current = $FilePath
    for ($hop = 0; $hop -lt 16; $hop++) {
        try {
            $item = Get-Item -LiteralPath $current -Force -ErrorAction Stop
        } catch {
            break
        }
        # Prefer .NET 6+ / PowerShell 7+ multi-hop resolver when available.
        if ($item.PSObject.Methods.Match("ResolveLinkTarget").Count -gt 0) {
            try {
                $finalTarget = $item.ResolveLinkTarget($true)
                if ($null -ne $finalTarget -and -not [string]::IsNullOrWhiteSpace($finalTarget.FullName)) {
                    return $finalTarget.FullName
                }
            } catch {
                # Fall through to manual LinkTarget/Target inspection.
            }
        }
        $next = ""
        if ($item.PSObject.Properties.Match("LinkTarget").Count -gt 0 -and -not [string]::IsNullOrWhiteSpace([string]$item.LinkTarget)) {
            $next = [string]$item.LinkTarget
        } elseif ($item.PSObject.Properties.Match("Target").Count -gt 0 -and $null -ne $item.Target) {
            $targets = @($item.Target)
            if ($targets.Count -gt 0 -and -not [string]::IsNullOrWhiteSpace([string]$targets[0])) {
                $next = [string]$targets[0]
            }
        }
        if ([string]::IsNullOrWhiteSpace($next)) {
            break
        }
        if ($next -match '^[A-Za-z]:[\\/]' -or $next.StartsWith("\\")) {
            $current = $next
        } elseif ($next.StartsWith("\") -or $next.StartsWith("/")) {
            $root = [System.IO.Path]::GetPathRoot([System.IO.Path]::GetFullPath($current))
            $current = [System.IO.Path]::GetFullPath((Join-Path $root $next.TrimStart("\", "/")))
        } else {
            $current = [System.IO.Path]::GetFullPath((Join-Path (Split-Path -Parent $current) $next))
        }
    }
    return $current
}

function Test-IsNPMPath([string]$NormPath) {
    return $NormPath.Contains("/node_modules/") -or
        $NormPath.Contains("/.pnpm/") -or
        $NormPath.Contains("/pnpm/global/") -or
        $NormPath.Contains("/pnpm-global/") -or
        $NormPath.Contains("/appdata/local/pnpm/") -or
        $NormPath.Contains("/.bun/") -or
        $NormPath.Contains("/bun/install/")
}

function Test-HasPnpmGlobalPkg([string]$RawPath) {
    if ([string]::IsNullOrWhiteSpace($RawPath)) {
        return $false
    }
    $parentDir = Split-Path -Parent $RawPath
    if ([string]::IsNullOrWhiteSpace($parentDir)) {
        return $false
    }
    $globalDir = Join-Path $parentDir "global"
    if (-not (Test-Path -LiteralPath $globalDir -PathType Container)) {
        return $false
    }
    foreach ($verDir in @(Get-ChildItem -LiteralPath $globalDir -Directory -ErrorAction SilentlyContinue)) {
        $pkgDir = Join-Path $verDir.FullName $NPMPackageRelPath
        if (Test-Path -LiteralPath $pkgDir -PathType Container) {
            return $true
        }
    }
    return $false
}

function Get-MiseUninstallCommand([string]$ToolDir) {
    switch ($ToolDir) {
        "npm-maybk-veri"    { return "mise uninstall npm:$NPMPackage" }
        "github-maybk-veri" { return "mise uninstall github:$Repo" }
        "ubi-maybk-veri"    { return "mise uninstall ubi:$Repo" }
        "aqua-maybk-veri"   { return "mise uninstall aqua:$Repo" }
        default             { return "mise uninstall $AppName" }
    }
}

# Mirrors internal/update/install_method.go precedence so package-manager-managed
# binaries are never removed out from under their manager.
function Get-ManagedUninstallCommand([string]$RawPath, [string]$ResolvedPath) {
    $candidates = @(
        (Normalize-PathForCompare $ResolvedPath),
        (Normalize-PathForCompare $RawPath)
    )
    $miseRuntimes = @("bun", "deno", "go", "node", "nodejs", "pnpm", "python", "rust", "yarn")

    # 1. mise
    $isMiseRuntime = $false
    foreach ($p in $candidates) {
        $idx = $p.IndexOf("/mise/installs/")
        if ($idx -ge 0) {
            $rest = $p.Substring($idx + "/mise/installs/".Length)
            $slash = $rest.IndexOf("/")
            if ($slash -gt 0) {
                $tool = $rest.Substring(0, $slash)
                if ($miseRuntimes -contains $tool) {
                    $isMiseRuntime = $true
                    break
                }
                return Get-MiseUninstallCommand $tool
            }
        }
    }
    $anyNPM = $false
    foreach ($p in $candidates) {
        if (Test-IsNPMPath $p) {
            $anyNPM = $true
            break
        }
    }
    if (-not $isMiseRuntime -and -not $anyNPM) {
        foreach ($p in $candidates) {
            if ($p.Contains("/mise/shims/")) {
                return "mise uninstall $AppName"
            }
        }
    }

    # 2. npm / pnpm / bun (including Windows .cmd/.ps1 shims)
    if ($anyNPM) {
        foreach ($p in $candidates) {
            if ($p.Contains("/.pnpm/") -or $p.Contains("/pnpm/global/") -or $p.Contains("/pnpm-global/") -or $p.Contains("/appdata/local/pnpm/")) {
                return "pnpm remove -g $NPMPackage"
            }
            if ($p.Contains("/.bun/") -or $p.Contains("/bun/install/")) {
                return "bun remove -g $NPMPackage"
            }
        }
        return "npm uninstall -g $NPMPackage"
    }
    foreach ($raw in @($RawPath, $ResolvedPath)) {
        if (-not [string]::IsNullOrWhiteSpace($raw) -and ($raw -match '\.(cmd|ps1)$')) {
            if (Test-HasPnpmGlobalPkg $raw) {
                return "pnpm remove -g $NPMPackage"
            }
            $parentDir = Split-Path -Parent $raw
            if (-not [string]::IsNullOrWhiteSpace($parentDir)) {
                $pkgDir = Join-Path $parentDir $NPMPackageRelPath
                if (Test-Path -LiteralPath $pkgDir -PathType Container) {
                    return "npm uninstall -g $NPMPackage"
                }
            }
        }
    }

    # 3. Scoop
    foreach ($p in $candidates) {
        if ($p.Contains("/scoop/apps/$AppName/") -or $p.Contains("/scoop/shims/")) {
            return "scoop uninstall $AppName"
        }
    }

    # 4. WinGet
    foreach ($p in $candidates) {
        if ($p.Contains("/microsoft/winget/packages/") -or
            $p.Contains("/winget/packages/") -or
            $p.Contains("/microsoft/winget/links/") -or
            $p.Contains("/winget/links/") -or
            $p.Contains("/microsoft/windowsapps/")) {
            return "winget uninstall $WinGetId"
        }
    }

    return ""
}

function Assert-NotManaged([string]$CandidatePath) {
    $resolved = Resolve-TargetLinkPath $CandidatePath
    $cmd = Get-ManagedUninstallCommand -RawPath $CandidatePath -ResolvedPath $resolved
    if (-not [string]::IsNullOrWhiteSpace($cmd)) {
        Fail "$AppName at $CandidatePath is managed by a package manager. Uninstall it with:`n  $cmd"
    }
}

function Test-IsReparsePoint([string]$PathToCheck) {
    try {
        $attr = [System.IO.File]::GetAttributes($PathToCheck)
        return [bool]($attr -band [System.IO.FileAttributes]::ReparsePoint)
    } catch {
        return $false
    }
}

function Test-DirIsEmpty([string]$DirPath) {
    if (-not (Test-Path -LiteralPath $DirPath -PathType Container)) {
        return $true
    }
    $children = @(Get-ChildItem -LiteralPath $DirPath -Force -ErrorAction SilentlyContinue)
    return ($children.Count -eq 0)
}

# Safe recursive directory removal that never traverses nested junctions or symlinks
# (avoids the Windows PowerShell 5.1 Remove-Item -Recurse reparse-point traversal bug).
function Remove-DirectoryNoFollow([string]$RootDir) {
    $dirInfo = New-Object System.IO.DirectoryInfo($RootDir)
    if (-not $dirInfo.Exists) {
        return
    }
    if ($dirInfo.Attributes -band [System.IO.FileAttributes]::ReparsePoint) {
        [System.IO.Directory]::Delete($dirInfo.FullName, $false)
        return
    }
    foreach ($entry in $dirInfo.EnumerateFileSystemInfos()) {
        $isReparse = [bool]($entry.Attributes -band [System.IO.FileAttributes]::ReparsePoint)
        $isDir = [bool]($entry.Attributes -band [System.IO.FileAttributes]::Directory)
        if ($isDir) {
            if ($isReparse) {
                [System.IO.Directory]::Delete($entry.FullName, $false)
            } else {
                Remove-DirectoryNoFollow $entry.FullName
            }
        } else {
            if ($entry.Attributes -band [System.IO.FileAttributes]::ReadOnly) {
                [System.IO.File]::SetAttributes($entry.FullName, ($entry.Attributes -band (-bnot [System.IO.FileAttributes]::ReadOnly)))
            }
            [System.IO.File]::Delete($entry.FullName)
        }
    }
    [System.IO.Directory]::Delete($dirInfo.FullName, $false)
}

function Remove-FromUserPath([string]$DirToRemove, [bool]$IsDryRun) {
    $normTarget = Normalize-PathForCompare $DirToRemove
    $removedPersistently = $false

    # Inspect HKCU\Environment read-only first, preserving REG_EXPAND_SZ entries (such as %USERPROFILE%).
    $readKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey("Environment", $false)
    $found = $false
    $newRawPath = ""
    $kind = [Microsoft.Win32.RegistryValueKind]::ExpandString
    if ($null -ne $readKey) {
        try {
            $rawPath = [string]$readKey.GetValue("Path", "", [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
            if (-not [string]::IsNullOrWhiteSpace($rawPath)) {
                $segments = @($rawPath -split ";" | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
                $kept = New-Object System.Collections.Generic.List[string]
                foreach ($seg in $segments) {
                    if ((Normalize-PathForCompare $seg) -eq $normTarget) {
                        $found = $true
                        continue
                    }
                    [void]$kept.Add($seg)
                }
                if ($found) {
                    $newRawPath = ($kept.ToArray() -join ";")
                    try {
                        $kind = $readKey.GetValueKind("Path")
                    } catch {
                        # Fall back to ExpandString if value kind cannot be queried.
                    }
                }
            }
        } finally {
            $readKey.Close()
        }
    }

    if ($found) {
        if ($IsDryRun) {
            Write-Host "[dry-run] Would remove $DirToRemove from user PATH"
            $removedPersistently = $true
        } else {
            $writeKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey("Environment", $true)
            if ($null -ne $writeKey) {
                try {
                    $writeKey.SetValue("Path", $newRawPath, $kind)
                    Write-Host "Removed $DirToRemove from your user PATH (new terminals will pick up the change)."
                    $removedPersistently = $true
                } finally {
                    $writeKey.Close()
                }
            }
        }
    }

    if (-not $IsDryRun -and -not [string]::IsNullOrWhiteSpace($env:Path)) {
        $sessionSegs = @($env:Path -split ";" | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
        $sessionKept = New-Object System.Collections.Generic.List[string]
        foreach ($seg in $sessionSegs) {
            if ((Normalize-PathForCompare $seg) -ne $normTarget) {
                [void]$sessionKept.Add($seg)
            }
        }
        $env:Path = ($sessionKept.ToArray() -join ";")
    }

    return $removedPersistently
}

function Remove-SafeVeriDir(
    [string]$DirPath,
    [string]$Label,
    [string]$UserHome,
    [string]$LocalAppData,
    [string]$ExpectedLeaf,
    [string]$ExpectedParentLeaf,
    [bool]$IsDryRun
) {
    if ([string]::IsNullOrWhiteSpace($DirPath) -or -not (Test-Path -LiteralPath $DirPath -PathType Container)) {
        return $false
    }
    if (Test-IsUnsafeRootDir $DirPath) {
        return $false
    }
    if (Test-IsReparsePoint $DirPath) {
        Write-Host "Skipping symlink/reparse point for ${Label}: $DirPath"
        return $false
    }
    $item = Get-Item -LiteralPath $DirPath -Force
    if ($item.Name.ToLowerInvariant() -ne $ExpectedLeaf.ToLowerInvariant()) {
        return $false
    }
    if (-not [string]::IsNullOrWhiteSpace($ExpectedParentLeaf)) {
        $parent = $item.Parent
        if ($null -eq $parent -or $parent.Name.ToLowerInvariant() -ne $ExpectedParentLeaf.ToLowerInvariant()) {
            return $false
        }
        if (Test-IsReparsePoint $parent.FullName) {
            Write-Host "Skipping symlink/reparse point parent for ${Label}: $DirPath"
            return $false
        }
    }
    $normDir = Normalize-PathForCompare $DirPath
    $normHome = Normalize-PathForCompare $UserHome
    $normLocal = Normalize-PathForCompare $LocalAppData
    if ($normDir -eq $normHome -or $normDir -eq "$normHome/.config" -or $normDir -eq "$normHome/.cache") {
        return $false
    }
    if (-not [string]::IsNullOrWhiteSpace($normLocal) -and ($normDir -eq $normLocal -or $normDir -eq "$normLocal/$AppName")) {
        return $false
    }
    if ($IsDryRun) {
        Write-Host "[dry-run] Would remove ${Label}: $DirPath"
        return $true
    }
    Remove-DirectoryNoFollow $DirPath
    Write-Host "Removed ${Label}: $DirPath"
    return $true
}

$userHome = if ($env:USERPROFILE) { $env:USERPROFILE } else { $HOME }
$localAppData = $env:LOCALAPPDATA
if ([string]::IsNullOrWhiteSpace($localAppData)) {
    if ([string]::IsNullOrWhiteSpace($userHome)) {
        if (-not $ExplicitInstallDir) {
            Fail "LOCALAPPDATA and USERPROFILE are not set; pass -InstallDir <dir>"
        }
    } else {
        $localAppData = Join-Path $userHome "AppData\Local"
    }
}
$DefaultRootDir = if (-not [string]::IsNullOrWhiteSpace($localAppData)) { Join-Path $localAppData $AppName } else { "" }
$DefaultInstallDir = if (-not [string]::IsNullOrWhiteSpace($DefaultRootDir)) { Join-Path $DefaultRootDir "bin" } else { "" }

if ($ExplicitInstallDir) {
    if (Test-IsUnsafeRootDir $InstallDir) {
        Fail "Refusing unsafe installation directory: $InstallDir"
    }
    $Dest = [System.IO.Path]::GetFullPath([Environment]::ExpandEnvironmentVariables($InstallDir.Trim().Trim('"'))).TrimEnd("\", "/")
} else {
    $Dest = [System.IO.Path]::GetFullPath($DefaultInstallDir).TrimEnd("\", "/")
}

$IsDefaultDest = (-not [string]::IsNullOrWhiteSpace($DefaultInstallDir)) -and
    ((Normalize-PathForCompare $Dest) -eq (Normalize-PathForCompare $DefaultInstallDir))
$TargetExe = Join-Path $Dest $Binary
$TargetNorm = Normalize-PathForCompare $TargetExe
$OldExe = "$TargetExe.old"
$RemovedBinary = $false

if (Test-Path -LiteralPath $TargetExe) {
    if (Test-Path -LiteralPath $TargetExe -PathType Container) {
        Fail "Target $TargetExe is a directory; refusing to remove"
    }
    Assert-NotManaged $TargetExe
    if ($DryRun) {
        Write-Host "[dry-run] Would remove $TargetExe"
    } else {
        try {
            Remove-Item -LiteralPath $TargetExe -Force
        } catch {
            Fail "Failed to remove $TargetExe (veri.exe may still be running, e.g. an active MCP server). Close running veri processes and retry. Details: $($_.Exception.Message)"
        }
        Write-Host "Removed $TargetExe"
    }
    $RemovedBinary = $true
} elseif (-not $ExplicitInstallDir) {
    $cmd = Get-Command -Name $AppName -CommandType Application,ExternalScript -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($null -ne $cmd -and -not [string]::IsNullOrWhiteSpace($cmd.Source)) {
        Assert-NotManaged $cmd.Source
        $otherDir = Split-Path -Parent $cmd.Source
        Fail "$Binary was not found at $TargetExe, but another installation exists at $($cmd.Source).`nRe-run with -InstallDir `"$otherDir`" (or set VERI_INSTALL_DIR) to remove it."
    }
    Write-Host "$Binary is not installed at $TargetExe."
} else {
    Write-Host "$Binary is not installed at $TargetExe."
}

if (Test-Path -LiteralPath $OldExe -PathType Leaf) {
    if ($DryRun) {
        Write-Host "[dry-run] Would remove leftover backup $OldExe"
    } else {
        try {
            Remove-Item -LiteralPath $OldExe -Force -ErrorAction Stop
            Write-Host "Removed leftover backup $OldExe"
        } catch {
            Write-Warning "Could not remove leftover backup $OldExe (it may still be in use)."
        }
    }
}

# Clean up user PATH only when Dest is the dedicated default directory or we removed veri.exe from an otherwise empty dir.
$destEmptyAfter = if ($DryRun) {
    if (-not (Test-Path -LiteralPath $Dest -PathType Container)) {
        $true
    } else {
        $remaining = @(Get-ChildItem -LiteralPath $Dest -Force -ErrorAction SilentlyContinue | Where-Object {
            $_.PSIsContainer -or ($_.Name -ne $Binary -and $_.Name -ne "$Binary.old")
        })
        ($remaining.Count -eq 0)
    }
} else {
    Test-DirIsEmpty $Dest
}

if ($IsDefaultDest -or ($RemovedBinary -and $destEmptyAfter)) {
    [void](Remove-FromUserPath -DirToRemove $Dest -IsDryRun ([bool]$DryRun))
} elseif ($RemovedBinary) {
    Write-Host "Kept $Dest on your user PATH because it still contains other files."
}

# Remove empty default %LOCALAPPDATA%\veri\bin directory (never following reparse points).
$removedDefaultBin = $false
if ($IsDefaultDest -and (Test-Path -LiteralPath $Dest -PathType Container) -and (-not (Test-IsReparsePoint $Dest)) -and $destEmptyAfter) {
    if ($DryRun) {
        Write-Host "[dry-run] Would remove empty directory $Dest"
    } else {
        Remove-Item -LiteralPath $Dest -Force -ErrorAction SilentlyContinue
    }
    $removedDefaultBin = $true
}

# Warn if another veri binary/shim resolves on PATH (works accurately under -DryRun too).
$otherCmd = $null
foreach ($cand in @(Get-Command -Name $AppName -CommandType Application,ExternalScript -All -ErrorAction SilentlyContinue)) {
    if ($null -ne $cand -and -not [string]::IsNullOrWhiteSpace($cand.Source)) {
        if ((Normalize-PathForCompare $cand.Source) -ne $TargetNorm) {
            $otherCmd = $cand
            break
        }
    }
}
if ($null -ne $otherCmd) {
    $otherRes = Resolve-TargetLinkPath $otherCmd.Source
    $otherMgr = Get-ManagedUninstallCommand -RawPath $otherCmd.Source -ResolvedPath $otherRes
    Write-Host ""
    if (-not [string]::IsNullOrWhiteSpace($otherMgr)) {
        Write-Host "Note: another $AppName installation remains on PATH at $($otherCmd.Source) (remove with: $otherMgr)."
    } else {
        Write-Host "Note: another $AppName installation remains on PATH at $($otherCmd.Source)."
    }
}

$configDir = if ($userHome) { Join-Path $userHome ".config\$AppName" } else { "" }
$cacheDir = if (-not [string]::IsNullOrWhiteSpace($DefaultRootDir)) { Join-Path $DefaultRootDir "cache" } else { "" }
$skillDir = if ($userHome) { Join-Path $userHome ".agents\skills\$AppName" } else { "" }

$xdgConfigDir = ""
if (-not [string]::IsNullOrWhiteSpace($env:XDG_CONFIG_HOME) -and (-not (Test-IsUnsafeRootDir $env:XDG_CONFIG_HOME))) {
    $candCfg = Join-Path $env:XDG_CONFIG_HOME.Trim() $AppName
    if ((Normalize-PathForCompare $candCfg) -ne (Normalize-PathForCompare $configDir)) {
        $xdgConfigDir = $candCfg
    }
}
$xdgCacheDir = ""
if (-not [string]::IsNullOrWhiteSpace($env:XDG_CACHE_HOME) -and (-not (Test-IsUnsafeRootDir $env:XDG_CACHE_HOME))) {
    $candCache = Join-Path $env:XDG_CACHE_HOME.Trim() $AppName
    if ((Normalize-PathForCompare $candCache) -ne (Normalize-PathForCompare $cacheDir)) {
        $xdgCacheDir = $candCache
    }
}

$removedDefaultCache = $false
if ($Purge) {
    $removedDefaultCache = Remove-SafeVeriDir -DirPath $cacheDir -Label "cache directory" -UserHome $userHome -LocalAppData $localAppData -ExpectedLeaf "cache" -ExpectedParentLeaf $AppName -IsDryRun ([bool]$DryRun)
    [void](Remove-SafeVeriDir -DirPath $configDir -Label "config & credentials directory" -UserHome $userHome -LocalAppData $localAppData -ExpectedLeaf $AppName -ExpectedParentLeaf ".config" -IsDryRun ([bool]$DryRun))

    $customNotes = New-Object System.Collections.Generic.List[string]
    if (-not [string]::IsNullOrWhiteSpace($env:VERI_CONFIG))      { [void]$customNotes.Add("  - VERI_CONFIG: $env:VERI_CONFIG") }
    if (-not [string]::IsNullOrWhiteSpace($env:VERI_SECRETS_DIR)) { [void]$customNotes.Add("  - VERI_SECRETS_DIR: $env:VERI_SECRETS_DIR") }
    if (-not [string]::IsNullOrWhiteSpace($env:VERI_CACHE_DIR))   { [void]$customNotes.Add("  - VERI_CACHE_DIR: $env:VERI_CACHE_DIR") }
    if (-not [string]::IsNullOrWhiteSpace($xdgConfigDir) -and (Test-Path -LiteralPath $xdgConfigDir)) { [void]$customNotes.Add("  - XDG_CONFIG_HOME: $xdgConfigDir") }
    if (-not [string]::IsNullOrWhiteSpace($xdgCacheDir) -and (Test-Path -LiteralPath $xdgCacheDir))   { [void]$customNotes.Add("  - XDG_CACHE_HOME: $xdgCacheDir") }
    if ($customNotes.Count -gt 0) {
        Write-Host ""
        Write-Host "Custom environment paths were not removed automatically:"
        foreach ($note in $customNotes) {
            Write-Host $note
        }
    }
} else {
    $keptNotes = New-Object System.Collections.Generic.List[string]
    if (-not [string]::IsNullOrWhiteSpace($configDir) -and (Test-Path -LiteralPath $configDir)) {
        [void]$keptNotes.Add("  - Config & encrypted keys: $configDir")
    }
    if (-not [string]::IsNullOrWhiteSpace($cacheDir) -and (Test-Path -LiteralPath $cacheDir)) {
        [void]$keptNotes.Add("  - Local disk cache:        $cacheDir")
    }
    if (-not [string]::IsNullOrWhiteSpace($xdgConfigDir) -and (Test-Path -LiteralPath $xdgConfigDir)) {
        [void]$keptNotes.Add("  - XDG config directory:    $xdgConfigDir")
    }
    if (-not [string]::IsNullOrWhiteSpace($xdgCacheDir) -and (Test-Path -LiteralPath $xdgCacheDir)) {
        [void]$keptNotes.Add("  - XDG cache directory:     $xdgCacheDir")
    }
    if ($keptNotes.Count -gt 0) {
        Write-Host ""
        Write-Host "Kept local data (pass -Purge or set VERI_PURGE=1 to remove default directories):"
        foreach ($note in $keptNotes) {
            Write-Host $note
        }
    }
}

# Remove empty default %LOCALAPPDATA%\veri root directory once bin/ and (under -Purge) cache/ are gone.
if (($removedDefaultBin -or $removedDefaultCache) -and
    (-not [string]::IsNullOrWhiteSpace($DefaultRootDir)) -and
    (Test-Path -LiteralPath $DefaultRootDir -PathType Container) -and
    (-not (Test-IsReparsePoint $DefaultRootDir))) {
    if ($DryRun) {
        $excluded = @()
        if ($removedDefaultBin) { $excluded += (Normalize-PathForCompare $Dest) }
        if ($removedDefaultCache) { $excluded += (Normalize-PathForCompare $cacheDir) }
        $rootSiblings = @(Get-ChildItem -LiteralPath $DefaultRootDir -Force -ErrorAction SilentlyContinue | Where-Object {
            $excluded -notcontains (Normalize-PathForCompare $_.FullName)
        })
        if ($rootSiblings.Count -eq 0) {
            Write-Host "[dry-run] Would remove empty directory $DefaultRootDir"
        }
    } elseif (Test-DirIsEmpty $DefaultRootDir) {
        Remove-Item -LiteralPath $DefaultRootDir -Force -ErrorAction SilentlyContinue
    }
}

if (-not [string]::IsNullOrWhiteSpace($skillDir) -and (Test-Path -LiteralPath $skillDir)) {
    Write-Host ""
    Write-Host "Optional Agent Skill still present at ${skillDir}:"
    Write-Host "  npx skills remove $AppName -g   (or: Remove-Item -Recurse -Force `"$skillDir`")"
}

if ($RemovedBinary -or $Purge) {
    Write-Host ""
    Write-Host "If you registered veri in an MCP client, remove the `"$AppName`" entry from its mcpServers config."
}
