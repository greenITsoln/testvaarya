#Requires -Version 5.1
param(
  [Parameter(Mandatory = $true, Position = 0)]
  [ValidatePattern('^(0[0-9]|1[0-8])$')]
  [string]$Phase,

  [switch]$Full
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$Root = Resolve-Path (Join-Path $PSScriptRoot '..')
Set-Location $Root

$nodeArgs = @('scripts/check.mjs', $Phase)
if ($Full.IsPresent) {
  $nodeArgs += '--full'
}

& node @nodeArgs
exit $LASTEXITCODE