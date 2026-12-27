$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$engine = Join-Path $root 'engines/soberlinkpack'
$expected = 'module github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack'
if (-not (Test-Path -LiteralPath (Join-Path $engine 'go.mod'))) { throw 'SoberLinkPack source is missing' }
if ((Get-Content -LiteralPath (Join-Path $engine 'go.mod') -TotalCount 1) -cne $expected) { throw 'SoberLinkPack module identity mismatch' }
Write-Output 'SoberLinkPack source identity OK. Historical notices and legacy compatibility identifiers are intentionally preserved.'
