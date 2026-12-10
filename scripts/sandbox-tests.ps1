# omega sandbox test runner.
#
# Two modes, one script:
#
#   host   powershell -File scripts\sandbox-tests.ps1 -Worktree <path> [-Gates go-vet,go-test,webui]
#          stages the tree and the toolchains it needs into the folder that
#          scripts\bench\windows-sandbox.wsb maps (C:\bench), starts a sandbox through the wsb
#          CLI, shares that folder into it, runs the gates there as SYSTEM and stops
#          the sandbox. Exit 0 only when every gate exited 0.
#
#   guest  -Guest
#          runs inside the sandbox: a pending spec means run the gates and write the
#          receipt into the shared folder; no spec means hand over to the smoke
#          (scripts\bench\sandbox-smoke.ps1), so opening the sandbox by hand still
#          proves the desktop boot.
#
# The host drives the wsb CLI because it is the one sandbox surface that reports a
# guest exit code; a .wsb logon command only fires for an interactive sign-in, which an
# unattended run does not have. The .wsb logon command stays for the hand-opened case.
#
# The gates here are the Go legs and the webui node suite. Journeys are CI-owned and
# never run locally, sandbox or not. The Wails window stays a native-machine proof:
# the sandbox has no WebView2 runtime, which is why the smoke records a fallback box.
#
# The sandbox has no package feed, so the host stages what the gates need beside the
# tree: the Go toolchain, node, the Go module cache and webui\node_modules. Mirrors are
# reused across runs (-RefreshToolchain re-mirrors; a changed go.sum refreshes the
# module cache), and the guest's build caches live in %TEMP%, which the sandbox discards.

param(
    [string]$Worktree = '',
    [string[]]$Gates = @('go-vet', 'go-test', 'webui'),
    [string]$Wsb = '',
    [string]$BenchRoot = '',
    [int]$TimeoutMinutes = 45,
    [switch]$RefreshToolchain,
    [switch]$KeepStaged,
    [switch]$Guest,
    [string]$SpecFile = ''
)

$ErrorActionPreference = 'Stop'
$Schema = 'omega-sandbox-tests/v1'

# name -> the gate it runs. `dir` is relative to the tree root.
$gateCatalogue = @{
    'go-vet'  = @{ File = 'go';   Args = @('vet', './...');             Dir = '' }
    'go-test' = @{ File = 'go';   Args = @('test', './...');            Dir = '' }
    'webui'   = @{ File = 'node'; Args = @('--test', 'test/*.test.ts'); Dir = 'webui' }
}

# Windows PowerShell 5.1 turns a native command's stderr into a terminating error
# while ErrorActionPreference is Stop, so every external call goes through here:
# output and exit code come back as data, never as an exception.
function Invoke-Native([string]$file, [string[]]$arguments) {
    $previous = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $text = (& $file @arguments 2>&1 | ForEach-Object { "$_" } | Out-String)
        $exit = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $previous
    }
    return [pscustomobject]@{ Output = $text; ExitCode = $exit }
}

# A receipt is written tmp-then-rename so the host's existence check is a completion
# signal, and without a BOM so any JSON reader (not only PowerShell) can read it.
function Write-JsonFile([string]$path, $value) {
    $dir = Split-Path -Parent $path
    if (-not (Test-Path -LiteralPath $dir)) { New-Item -ItemType Directory -Force -Path $dir | Out-Null }
    $json = $value | ConvertTo-Json -Depth 8
    $tmp = "$path.tmp"
    [System.IO.File]::WriteAllText($tmp, $json, (New-Object System.Text.UTF8Encoding($false)))
    Move-Item -LiteralPath $tmp -Destination $path -Force
}

function Read-JsonFile([string]$path) {
    return (Get-Content -LiteralPath $path -Raw | ConvertFrom-Json)
}

function Stop-Fatal([string]$message) {
    Write-Host "FATAL: sandbox-tests: $message"
    exit 2
}

# robocopy exit codes 0-7 are success (1 = files copied, 3 = extra files present);
# 8 and above are failures, and swallowing one would stage a half tree silently.
function Sync-Dir([string]$source, [string]$dest, [string[]]$ExcludeDirs = @(), [string[]]$ExcludeFiles = @()) {
    $rcargs = @($source, $dest, '/MIR', '/NFL', '/NDL', '/NJH', '/NJS', '/NP', '/R:1', '/W:1', '/MT:8')
    if ($ExcludeDirs.Count -gt 0) { $rcargs += '/XD'; $rcargs += $ExcludeDirs }
    if ($ExcludeFiles.Count -gt 0) { $rcargs += '/XF'; $rcargs += $ExcludeFiles }
    $run = Invoke-Native 'robocopy.exe' $rcargs
    if ($run.ExitCode -ge 8) { throw "robocopy $source -> $dest failed (rc $($run.ExitCode)): $($run.Output)" }
}

# The wsb CLI is a Store-app binary, so PATH is not a promise: try it, then the
# package's install location. Absent means the old WindowsSandbox.exe-only build, which
# reports no guest exit code and cannot be this door.
function Resolve-WsbCli {
    $onPath = Get-Command 'wsb.exe' -ErrorAction SilentlyContinue
    if ($onPath) { return $onPath.Source }
    $package = Get-AppxPackage -Name 'MicrosoftWindows.WindowsSandbox' -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($package) {
        $candidate = Join-Path $package.InstallLocation 'wsb.exe'
        if (Test-Path -LiteralPath $candidate) { return $candidate }
    }
    return ''
}

# The CLI's own exit code only reports that it ran: a guest failure rides the payload
# ({"ExitCode": n}) with rc 0. Anything else is a CLI-level failure worth throwing.
function Invoke-Wsb([string[]]$arguments) {
    $run = Invoke-Native $script:WsbCli $arguments
    if ($run.ExitCode -ne 0) {
        throw "wsb $($arguments -join ' ') failed (rc $($run.ExitCode)): $($run.Output.Trim())"
    }
    if (-not $run.Output.Trim()) { return $null }
    return ($run.Output | ConvertFrom-Json)
}

# A hung gate must not hang the battery: the exec waits under the run budget, and a
# timeout returns a sentinel the caller reports as a missing receipt.
function Invoke-WsbExec([string[]]$arguments, [int]$timeoutSeconds) {
    $job = Start-Job -ScriptBlock {
        param($cli, $argv)
        $text = (& $cli @argv 2>&1 | ForEach-Object { "$_" } | Out-String)
        [pscustomobject]@{ Output = $text; ExitCode = $LASTEXITCODE }
    } -ArgumentList $script:WsbCli, $arguments
    try {
        if (-not (Wait-Job $job -Timeout $timeoutSeconds)) {
            Stop-Job $job -ErrorAction SilentlyContinue
            return [pscustomobject]@{ Output = ''; ExitCode = -1; TimedOut = $true }
        }
        $run = Receive-Job $job
        if ($run.Output -notmatch '\S') { return [pscustomobject]@{ Output = ''; ExitCode = -1; TimedOut = $false } }
        $exit = [int]($run.Output | ConvertFrom-Json).ExitCode
        return [pscustomobject]@{ Output = $run.Output; ExitCode = $exit; TimedOut = $false }
    } finally {
        Remove-Job $job -Force -ErrorAction SilentlyContinue
    }
}

# ---------------------------------------------------------------------------
# guest: run the spec, write the receipt.
# ---------------------------------------------------------------------------

function Invoke-GuestRun([string]$specPath) {
    $spec = Read-JsonFile $specPath
    if (-not (Test-Path -LiteralPath $spec.tree -PathType Container)) {
        throw "spec tree is missing: $($spec.tree)"
    }
    New-Item -ItemType Directory -Force -Path $spec.out | Out-Null
    Start-Transcript -Path (Join-Path $spec.out 'guest.log') -Force | Out-Null

    $bench = Split-Path -Parent (Split-Path -Parent $specPath)
    $toolRoot = Join-Path $bench 'sandbox-tests\toolchain'
    $env:PATH = "$toolRoot\go\bin;$toolRoot\nodejs;$env:PATH"
    # The suite speaks to the host's own toolbox: harness/mcp starts python3 and a
    # coreutils `cat` as stdio servers. The host stage mirrors those, so the guest
    # measures the tree, not a thinner PATH.
    foreach ($dir in @("$toolRoot\hosttools\python", "$toolRoot\hosttools\usr\bin")) {
        if (Test-Path -LiteralPath $dir) { $env:PATH = "$dir;$env:PATH" }
    }
    $env:GOROOT = Join-Path $toolRoot 'go'
    $env:GOPATH = Join-Path $env:TEMP 'omega-sandbox-gopath'
    $env:GOMODCACHE = Join-Path $toolRoot 'gomodcache'
    $env:GOCACHE = Join-Path $env:TEMP 'omega-sandbox-gocache'
    $env:GOPROXY = 'off'
    $env:GOTOOLCHAIN = 'local'
    $env:GOWORK = 'off'
    Remove-Item Env:GOFLAGS -ErrorAction SilentlyContinue

    Write-Host "sandbox run $($spec.run) - tree $($spec.tree)"
    Write-Host "  go: $((Invoke-Native 'go' @('version')).Output.Trim())"
    Write-Host "  node: $((Invoke-Native 'node' @('--version')).Output.Trim())"
    foreach ($name in @('python3', 'cat')) {
        $tool = Get-Command $name -ErrorAction SilentlyContinue
        $where = 'missing'
        if ($tool -and $tool.Source) { $where = $tool.Source }
        Write-Host "  ${name}: $where"
    }

    $started = (Get-Date).ToUniversalTime()
    $results = @()
    foreach ($gate in @($spec.gates)) {
        $dir = $spec.tree
        if ($gate.dir) { $dir = Join-Path $spec.tree $gate.dir }
        $command = (@($gate.file) + @($gate.args)) -join ' '
        Write-Host "==> gate $($gate.name): $command"
        $t0 = Get-Date
        Push-Location -LiteralPath $dir
        try { $run = Invoke-Native $gate.file @($gate.args) } finally { Pop-Location }
        $secs = [math]::Round(((Get-Date) - $t0).TotalSeconds, 1)
        $logName = "$($gate.name).log"
        Set-Content -Path (Join-Path $spec.out $logName) -Value $run.Output -Encoding UTF8
        $tail = @(($run.Output -split "`r?`n") | Select-Object -Last 20)
        foreach ($line in $tail) { Write-Host "  $line" }
        Write-Host "  exit $($run.ExitCode) in ${secs}s"
        $results += [pscustomobject]@{
            name       = $gate.name
            command    = $command
            dir        = $gate.dir
            exit_code  = $run.ExitCode
            duration_s = $secs
            log        = $logName
            tail       = $tail
        }
    }

    $finished = (Get-Date).ToUniversalTime()
    $failed = @($results | Where-Object { $_.exit_code -ne 0 })
    $receipt = [pscustomobject]@{
        schema       = $Schema
        run          = $spec.run
        worktree     = $spec.worktree
        head         = $spec.head
        dirty_files  = $spec.dirty_files
        sandbox      = 'windows-sandbox'
        started_utc  = $started.ToString('yyyy-MM-ddTHH:mm:ssZ')
        finished_utc = $finished.ToString('yyyy-MM-ddTHH:mm:ssZ')
        duration_s   = [math]::Round(($finished - $started).TotalSeconds, 1)
        ok           = ($failed.Count -eq 0)
        gates        = @($results)
    }
    Write-JsonFile (Join-Path $spec.out 'receipt.json') $receipt
    Write-Host "receipt: $(Join-Path $spec.out 'receipt.json')"
    # Stop-Transcript returns a status string: left on the pipeline it would join the
    # function's return value and make the guest's exit code a string.
    Stop-Transcript -ErrorAction SilentlyContinue | Out-Null
    if ($failed.Count -eq 0) { return 0 }
    return 1
}

# ---------------------------------------------------------------------------
# host: stage, launch, collect.
# ---------------------------------------------------------------------------

if ($Guest) {
    if (-not $SpecFile) { $SpecFile = 'C:\bench\sandbox-tests\pending.json' }
    if (-not (Test-Path -LiteralPath $SpecFile)) {
        $bench = Split-Path -Parent (Split-Path -Parent $SpecFile)
        $smoke = Join-Path $bench 'sandbox-smoke.ps1'
        if (-not (Test-Path -LiteralPath $smoke)) {
            throw "guest: no pending spec at $SpecFile and no $smoke to hand over to"
        }
        Write-Host "guest: no pending test spec - running the desktop smoke"
        & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $smoke
        exit $LASTEXITCODE
    }
    try {
        exit (Invoke-GuestRun $SpecFile)
    } catch {
        # A crash still owes the host a receipt: an absent receipt cannot be told apart
        # from a sandbox that never ran, and the host would report the wrong failure.
        try {
            $spec = Read-JsonFile $SpecFile
            New-Item -ItemType Directory -Force -Path $spec.out | Out-Null
            Write-JsonFile (Join-Path $spec.out 'receipt.json') ([pscustomobject]@{
                schema      = $Schema
                run         = $spec.run
                worktree    = $spec.worktree
                head        = $spec.head
                dirty_files = $spec.dirty_files
                sandbox     = 'windows-sandbox'
                ok          = $false
                error       = "$($_.Exception.Message)"
                gates       = @()
            })
        } catch { }
        Write-Host "FATAL: guest: $($_.Exception.Message)"
        exit 1
    }
}

# ---- preconditions (refuse before anything is staged or launched) ---------

if (-not $Worktree) { Stop-Fatal "-Worktree is required" }
if (-not (Test-Path -LiteralPath $Worktree -PathType Container)) {
    Stop-Fatal "no worktree at $Worktree"
}
if (-not (Test-Path -LiteralPath (Join-Path $Worktree 'go.mod'))) {
    Stop-Fatal "$Worktree is not an omega checkout (no go.mod)"
}
if (-not $Wsb) {
    $Wsb = Join-Path $PSScriptRoot 'bench\windows-sandbox.wsb'
}
if (-not (Test-Path -LiteralPath $Wsb)) { Stop-Fatal "no sandbox config at $Wsb" }
$config = [xml](Get-Content -LiteralPath $Wsb -Raw)
$mapped = @($config.Configuration.MappedFolders.MappedFolder)
if ($mapped.Count -lt 1) { Stop-Fatal "$Wsb maps no folder - the tree has no way into the sandbox" }
if (-not $BenchRoot) { $BenchRoot = $mapped[0].HostFolder }
$guestBench = $mapped[0].SandboxFolder

$specGates = @()
# -File leaves a comma list as one array element on some callers and an array on
# others: split every element so both spellings name the same gates.
$gateNames = @($Gates | ForEach-Object { $_ -split ',' } | ForEach-Object { $_.Trim() } | Where-Object { $_ })
foreach ($name in $gateNames) {
    if (-not $gateCatalogue.ContainsKey($name)) {
        Stop-Fatal "unknown gate '$name' (known: $(($gateCatalogue.Keys | Sort-Object) -join ', '))"
    }
    $gate = $gateCatalogue[$name]
    $specGates += [pscustomobject]@{ name = $name; file = $gate.File; args = @($gate.Args); dir = $gate.Dir }
}
if ($specGates.Count -eq 0) { Stop-Fatal "no gates named" }

if (-not (Test-Path -LiteralPath $BenchRoot -PathType Container)) {
    Stop-Fatal "bench folder is missing: $BenchRoot (it is the HostFolder in $Wsb - create it or edit the config for this machine)"
}
$script:WsbCli = Resolve-WsbCli
if (-not $script:WsbCli) {
    Stop-Fatal "the wsb CLI is missing (Windows Sandbox without the sandbox CLI: no wsb.exe on PATH or in the MicrosoftWindows.WindowsSandbox package). Install the Windows Sandbox app, or run the battery natively"
}
$memory = $config.Configuration.MemoryInMB
$guestXml = '<Configuration><Networking>Disable</Networking>'
if ($memory) { $guestXml += "<MemoryInMB>$memory</MemoryInMB>" }
$guestXml += '</Configuration>'

$stateDir = Join-Path $BenchRoot 'sandbox-tests'
New-Item -ItemType Directory -Force -Path $stateDir | Out-Null
$lockPath = Join-Path $stateDir 'run.lock'
if (Test-Path -LiteralPath $lockPath) {
    $holder = (Get-Content -LiteralPath $lockPath -Raw).Trim()
    if ($holder -match '^\d+$' -and (Get-Process -Id ([int]$holder) -ErrorAction SilentlyContinue)) {
        Write-Host "FATAL: sandbox-tests: another run (pid $holder) holds $lockPath - one sandbox at a time"
        exit 3
    }
}
Set-Content -Path $lockPath -Value $PID -Encoding ASCII

$pendingPath = Join-Path $stateDir 'pending.json'
$keepPending = $false
try {
    # ---- the toolchains, mirrored once into the mapped folder -------------
    $toolRoot = Join-Path $stateDir 'toolchain'
    $goRoot = (& go env GOROOT).Trim()
    $goCache = (& go env GOMODCACHE).Trim()
    $nodeDir = Split-Path -Parent (Get-Command node -ErrorAction Stop).Source

    if ($RefreshToolchain -or -not (Test-Path -LiteralPath (Join-Path $toolRoot 'go\bin\go.exe'))) {
        Write-Host "staging the Go toolchain from $goRoot"
        Sync-Dir $goRoot (Join-Path $toolRoot 'go')
    }
    if ($RefreshToolchain -or -not (Test-Path -LiteralPath (Join-Path $toolRoot 'nodejs\node.exe'))) {
        Write-Host "staging node from $nodeDir"
        Sync-Dir $nodeDir (Join-Path $toolRoot 'nodejs')
    }

    # The toolbox the suite shells out to: python3 (harness/mcp starts it as a stdio
    # server) and the coreutils the host itself resolves (`cat` plays the same part).
    # Probed, not assumed: a host that lacks one stages nothing, and its gates red the
    # same way they would natively.
    $hostTools = Join-Path $toolRoot 'hosttools'
    foreach ($tool in @(
            @{ Exe = 'python3.exe'; Dest = 'python' },
            @{ Exe = 'cat.exe'; Dest = 'usr\bin' }
        )) {
        $found = Get-Command $tool.Exe -ErrorAction SilentlyContinue
        if (-not $found) { continue }
        $dest = Join-Path $hostTools $tool.Dest
        if ($RefreshToolchain -or -not (Test-Path -LiteralPath (Join-Path $dest $tool.Exe))) {
            Write-Host "staging $($tool.Exe) from $(Split-Path -Parent $found.Source)"
            Sync-Dir (Split-Path -Parent $found.Source) $dest
        }
    }

    $goSum = Join-Path $Worktree 'go.sum'
    $depStamp = 'none'
    if (Test-Path -LiteralPath $goSum) { $depStamp = (Get-FileHash -LiteralPath $goSum -Algorithm SHA256).Hash }
    $stampPath = Join-Path $toolRoot 'gomodcache.stamp'
    $cacheStale = $RefreshToolchain -or -not (Test-Path -LiteralPath (Join-Path $toolRoot 'gomodcache'))
    if (-not $cacheStale -and (Test-Path -LiteralPath $stampPath)) {
        $cacheStale = ((Get-Content -LiteralPath $stampPath -Raw).Trim() -ne $depStamp)
    }
    if ($cacheStale) {
        Write-Host "staging the Go module cache from $goCache (go.sum changed or first run)"
        Sync-Dir $goCache (Join-Path $toolRoot 'gomodcache')
        Set-Content -Path $stampPath -Value $depStamp -Encoding ASCII
    }

    # webui\node_modules sits above the staged tree, so node's own lookup walks into
    # it from webui\test without a junction the share cannot carry.
    $modulesDest = Join-Path $stateDir 'node_modules'
    $commonDir = ''
    $probe = Invoke-Native 'git' @('-C', $Worktree, 'rev-parse', '--path-format=absolute', '--git-common-dir')
    if ($probe.ExitCode -eq 0) { $commonDir = $probe.Output.Trim() }
    $mainRoot = ''
    if ($commonDir) { $mainRoot = Split-Path -Parent $commonDir }
    $modulesSource = ''
    if ($mainRoot) { $modulesSource = Join-Path $mainRoot 'webui\node_modules' }
    $wantsWebui = @($specGates | Where-Object { $_.name -eq 'webui' }).Count -gt 0
    if ($wantsWebui) {
        if (-not $modulesSource -or -not (Test-Path -LiteralPath $modulesSource -PathType Container)) {
            Stop-Fatal "the webui gate needs node_modules and none was found: probed '$modulesSource' (run npm ci in the main checkout, or name gates without webui)"
        }
        if ($RefreshToolchain -or -not (Test-Path -LiteralPath $modulesDest)) {
            Write-Host "staging webui\node_modules from $modulesSource"
            Sync-Dir $modulesSource $modulesDest
        }
    }

    # ---- the tree ---------------------------------------------------------
    $run = (Get-Date).ToUniversalTime().ToString('yyyyMMddTHHmmssZ')
    $relTree = "sandbox-tests\runs\$run\tree"
    $relOut = "sandbox-tests\out\$run"
    $treeHost = Join-Path $BenchRoot $relTree
    $outHost = Join-Path $BenchRoot $relOut
    $guestTree = Join-Path $guestBench $relTree
    $guestOut = Join-Path $guestBench $relOut
    Write-Host "staging the tree from $Worktree"
    # A worktree carries .git as a file and a shared node_modules as a junction: neither
    # can be copied meaningfully, and the gates do not read either. bin/ and dist/ are
    # host build output.
    Sync-Dir $Worktree $treeHost @('.git', 'node_modules', 'bin', 'dist') @('.git')

    $head = ''
    $headProbe = Invoke-Native 'git' @('-C', $Worktree, 'rev-parse', 'HEAD')
    if ($headProbe.ExitCode -eq 0) { $head = $headProbe.Output.Trim() }
    $dirty = 0
    $statusProbe = Invoke-Native 'git' @('-C', $Worktree, 'status', '--porcelain')
    if ($statusProbe.ExitCode -eq 0) {
        $dirty = @(($statusProbe.Output -split "`r?`n") | Where-Object { $_.Trim() }).Count
    }

    # The guest runs the script from the mapped folder, so the copy there is the one
    # the .wsb's logon command finds.
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'sandbox-tests.ps1') -Destination (Join-Path $BenchRoot 'sandbox-tests.ps1') -Force
    $smokeSource = Join-Path $PSScriptRoot 'bench\sandbox-smoke.ps1'
    if (Test-Path -LiteralPath $smokeSource) {
        Copy-Item -LiteralPath $smokeSource -Destination (Join-Path $BenchRoot 'sandbox-smoke.ps1') -Force
    }

    $spec = [pscustomobject]@{
        schema      = $Schema
        run         = $run
        worktree    = $Worktree
        head        = $head
        dirty_files = $dirty
        tree        = $guestTree
        out         = $guestOut
        gates       = @($specGates)
    }
    Write-JsonFile $pendingPath $spec

    # ---- start the sandbox, share the bench in, run the gates -------------
    Write-Host "starting the sandbox - gates: $(($specGates | ForEach-Object { $_.name }) -join ', ')"
    $started = Invoke-Wsb @('start', '-c', $guestXml, '--raw')
    $sandboxId = $started.Id
    if (-not $sandboxId) { throw "wsb start returned no sandbox id" }
    $receiptPath = Join-Path $outHost 'receipt.json'
    $guestPending = Join-Path $guestBench 'sandbox-tests\pending.json'
    try {
        # The VM is up some seconds before it accepts a command; exec is the door.
        $ready = $false
        $deadline = (Get-Date).AddSeconds(120)
        while ((Get-Date) -lt $deadline) {
            $probe = Invoke-WsbExec @('exec', '--id', $sandboxId, '-c', 'cmd /c exit 0', '-r', 'System', '--raw') 20
            if (-not $probe.TimedOut -and $probe.ExitCode -eq 0) { $ready = $true; break }
            Start-Sleep -Seconds 2
        }
        if (-not $ready) { throw "the sandbox did not accept exec within 120s" }

        Write-Host "sharing $BenchRoot as $guestBench"
        $null = Invoke-Wsb @('share', '--id', $sandboxId, '-f', $BenchRoot, '-s', $guestBench, '-w', '--raw')

        # SYSTEM exists without an interactive sign-in, which is what a worker run has.
        $guestScript = Join-Path $guestBench 'sandbox-tests.ps1'
        Write-Host "running the gates inside the sandbox"
        $guestRun = Invoke-WsbExec @('exec', '--id', $sandboxId, '-c',
            "powershell.exe -NoProfile -ExecutionPolicy Bypass -File $guestScript -Guest -SpecFile $guestPending",
            '-r', 'System', '--raw') ($TimeoutMinutes * 60)
        if ($guestRun.TimedOut) { throw "the sandbox run exceeded $TimeoutMinutes min and the sandbox was stopped" }
        Write-Host "guest exit $($guestRun.ExitCode)"
    } finally {
        if ($sandboxId) {
            try { Invoke-Wsb @('stop', '--id', $sandboxId, '--raw') | Out-Null }
            catch { Write-Host "warning: could not stop sandbox $sandboxId : $($_.Exception.Message)" }
        }
    }

    if (-not (Test-Path -LiteralPath $receiptPath)) {
        $keepPending = $true
        Write-Host "FATAL: sandbox-tests: the guest exited without a receipt. The staged spec stays at $pendingPath and the tree at $treeHost; rerun -Guest in a sandbox by hand to watch it."
        exit 3
    }

    $receipt = Read-JsonFile $receiptPath
    foreach ($gate in @($receipt.gates)) {
        Write-Host ("GATE {0} exit {1} in {2}s" -f $gate.name, $gate.exit_code, $gate.duration_s)
    }
    Write-Host "receipt: $receiptPath"
    if ($receipt.ok) {
        Write-Host "RESULT: PASS (tree $($receipt.head), dirty files $($receipt.dirty_files))"
        if (-not $KeepStaged) { Remove-Item -Recurse -Force -LiteralPath (Join-Path $stateDir "runs\$run") -ErrorAction SilentlyContinue }
        exit 0
    }
    Write-Host "RESULT: FAIL (tree $($receipt.head), dirty files $($receipt.dirty_files)) - the log tail of each red gate is in $receiptPath"
    exit 1
} catch {
    Write-Host "FATAL: sandbox-tests: $($_.Exception.Message)"
    exit 2
} finally {
    if (-not $keepPending) { Remove-Item -LiteralPath $pendingPath -Force -ErrorAction SilentlyContinue }
    Remove-Item -LiteralPath $lockPath -Force -ErrorAction SilentlyContinue
}
