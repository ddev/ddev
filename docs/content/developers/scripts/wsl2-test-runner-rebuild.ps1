# Replaces the Ubuntu distro of a WSL2 Buildkite runner with a fresh Ubuntu from
# `wsl --install Ubuntu`, keeping its agent token, hostname, icinga2 and ngrok config.
# Put wsl2-test-runner-setup.sh next to this script in C:\Users\testbot, then run:
#   powershell -ExecutionPolicy Bypass -File wsl2-test-runner-rebuild.ps1 -DockerType wsl2|dockerforwindows
# Don't open the new distro until this finishes: its first-launch prompts hold up the setup.
# After a failed step, rerunning skips the steps already done.
param([Parameter(Mandatory = $true)][ValidateSet('wsl2', 'dockerforwindows')][string]$DockerType)

$env:WSL_UTF8 = 1
$ProgressPreference = 'SilentlyContinue'
$dir       = 'C:\Users\testbot'
$setup     = "$dir\wsl2-test-runner-setup.sh"
$backup    = "$dir\testbot-distro-backup.tgz"
$installed = "$dir\wsl-rebuild-installed"
$log       = "$dir\wsl2-test-runner-setup.log"
$wslSetup  = '/mnt/c/Users/testbot/wsl2-test-runner-setup.sh'
$wslBackup = '/mnt/c/Users/testbot/testbot-distro-backup.tgz'

function Get-UbuntuKey {
  Get-ChildItem 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Lxss' |
    Where-Object { (Get-ItemProperty $_.PSPath).DistributionName -eq 'Ubuntu' }
}
function Get-UbuntuVhd {
  $k = Get-UbuntuKey
  if ($k) { Join-Path (Get-ItemProperty $k.PSPath).BasePath 'ext4.vhdx' }
}

if (-not (Test-Path $setup)) { "missing $setup"; exit 1 }

if (-not (Test-Path $installed)) {
  # Ubuntu can already be gone when an earlier run stopped after unregistering it.
  $old = Get-UbuntuVhd
  if ($old) {
    $busy = wsl.exe -d Ubuntu -u root -e sh -c "ps -eo args | grep -v grep | grep -c 'buildkite-agent bootstrap'"
    if ("$busy".Trim() -ne '0') { "agent is running a job, not touching it"; exit 1 }
  } elseif (-not (Test-Path $backup)) { "no Ubuntu distro and no backup in $backup"; exit 1 }

  "--- back up agent, icinga2 and ngrok config from the old distro"
  if ($old -and -not (Test-Path $backup)) {
    wsl.exe -d Ubuntu -u root -e bash $wslSetup backup $wslBackup
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path $backup)) { "backup failed, Ubuntu untouched"; exit 1 }
  }
  "old disk: $old"

  "--- .wslconfig: stop making new disks sparse"
  $cfg = "$env:USERPROFILE\.wslconfig"
  if (Test-Path $cfg) {
    Copy-Item $cfg "$cfg.bak" -Force
    Set-Content -Path $cfg -Encoding ascii -Value (Get-Content $cfg | Where-Object { $_ -notmatch '^\s*sparseVhd\s*=' })
    Get-Content $cfg
  }

  "--- stop Docker Desktop and WSL"
  if (Get-Process 'Docker Desktop' -ErrorAction SilentlyContinue) {
    docker desktop stop 2>&1
    Stop-Process -Name 'Docker Desktop', 'com.docker.backend' -Force -ErrorAction SilentlyContinue
  }
  wsl.exe --shutdown
  Start-Sleep 10

  "--- unregister Ubuntu (deletes the old disk)"
  if ($old) {
    wsl.exe --unregister Ubuntu
    if ($LASTEXITCODE -ne 0) { "unregister failed"; exit 1 }
  }

  "--- install Ubuntu 26.04"
  wsl.exe --install Ubuntu --no-launch
  # This can first enable the Virtual Machine Platform feature, which needs a
  # reboot before the install works.
  if ($LASTEXITCODE -ne 0 -or -not (Get-UbuntuVhd)) { "install failed; reboot if it asked for one, then rerun this script"; exit 1 }
  wsl.exe --set-default Ubuntu
  New-Item -ItemType File $installed -Force | Out-Null
}

"--- setup, logged to $log"
wsl.exe -d Ubuntu -u root -e env BUILDKITE_DOCKER_TYPE=$DockerType TESTBOT_BACKUP=$wslBackup bash $wslSetup 2>&1 | Tee-Object $log
if ($LASTEXITCODE -ne 0 -and (Select-String -Quiet "systemd isn't running" $log)) {
  wsl.exe --terminate Ubuntu
  wsl.exe -d Ubuntu -u root -e env BUILDKITE_DOCKER_TYPE=$DockerType TESTBOT_BACKUP=$wslBackup bash $wslSetup 2>&1 | Tee-Object $log
}
if ($LASTEXITCODE -ne 0) { "SETUP FAILED, see $log. Fix it, then rerun this script; it skips the reinstall."; exit 1 }
"RunOOBE: $((Get-ItemProperty (Get-UbuntuKey).PSPath).RunOOBE), expect 0"

$vhd = Get-UbuntuVhd
"new disk: $vhd sparse=$([bool]((Get-Item $vhd).Attributes -band [IO.FileAttributes]::SparseFile))"
Remove-Item $installed
Rename-Item $backup "testbot-distro-backup-$(Get-Date -Format yyyyMMdd-HHmm).tgz"

"--- rebooting in 30s; this frees the old disk's space and starts the agent"
shutdown.exe /r /t 30 /c "Restart after WSL2 runner rebuild"
