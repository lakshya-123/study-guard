# Moves the mouse by one pixel and back every 8 seconds, so Windows sees someone at the laptop, unless the
# file named by the first argument exists (the tests create it to let the laptop go idle for real).
param([string]$StopFile)
Add-Type -TypeDefinition (Get-Content (Join-Path $PSScriptRoot 'Win32.cs') -Raw)
while ($true) {
  if (-not (Test-Path $StopFile)) { [E2E]::Jiggle() | Out-Null }
  Start-Sleep -Seconds 8
}
