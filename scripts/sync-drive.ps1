param(
  [ValidateSet("push", "pull")]
  [string]$Mode = "push",
  [string]$FolderId = "1TTJ64VLrOuUfujwNhUtMQNLiwwQ_AXhD",
  [string]$ParentName = "Morneven",
  [string]$FolderName = "Gemora-World-Pulse"
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
$ColabDir = Join-Path $RepoRoot "colab"

function Invoke-GDriveRetry {
  param([string[]]$ArgsList, [int]$MaxAttempts = 5)
  $delay = 3
  for ($i = 1; $i -le $MaxAttempts; $i++) {
    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
      $out = & gdrive @ArgsList 2>&1
      $code = $LASTEXITCODE
    } finally {
      $ErrorActionPreference = $prevEap
    }
    if ($code -eq 0) {
      return ($out | Out-String).Trim()
    }
    $text = ($out | Out-String)
    if ($text -match "RATE_LIMIT_EXCEEDED|403|429|quota" -and $i -lt $MaxAttempts) {
      Write-Warning "Drive rate limit on attempt $i/$MaxAttempts; retrying in ${delay}s..."
      Start-Sleep -Seconds $delay
      $delay = [Math]::Min($delay * 2, 45)
      continue
    }
    throw "gdrive failed ($code): $text"
  }
}

Write-Host "Packaging source archive..."
$SrcTar = Join-Path $ColabDir "gemora-world-pulse-src.tar.gz"
Push-Location $RepoRoot
try {
  tar --exclude="./data" --exclude="./colab/bin" --exclude="./colab/*.tar.gz" --exclude="./docs/*.pdf" -czf $SrcTar .
} finally {
  Pop-Location
}

if ($Mode -eq "push") {
  if (-not $FolderId) {
    $mk = Invoke-GDriveRetry -ArgsList @("mutate", "mkdir", $ParentName)
    if ($mk -match "ID:\s*([A-Za-z0-9_-]+)") { $parentId = $Matches[1] } else { throw "Could not parse parent ID: $mk" }
    $mk2 = Invoke-GDriveRetry -ArgsList @("mutate", "mkdir", $FolderName, "--parent", $parentId)
    if ($mk2 -match "ID:\s*([A-Za-z0-9_-]+)") { $FolderId = $Matches[1] } else { throw "Could not parse folder ID: $mk2" }
  }

  $existingJson = Invoke-GDriveRetry -ArgsList @("readonly", "ls", $FolderId, "--max", "100", "--json")
  $existing = @()
  if ($existingJson -and $existingJson -ne "null") {
    $existing = $existingJson | ConvertFrom-Json
  }

  $uploads = @(
    (Join-Path $ColabDir "WorldPulse_Colab_Lab.ipynb"),
    $SrcTar
  )
  $linuxBin = Join-Path $ColabDir "bin\worldpulse-linux-amd64"
  if (Test-Path $linuxBin) { $uploads += $linuxBin }

  foreach ($f in $uploads) {
    $leaf = Split-Path -Leaf $f
    $hit = $existing | Where-Object { $_.name -eq $leaf } | Select-Object -First 1
    if ($hit) {
      Write-Host "Updating $leaf ($($hit.id))..."
      Invoke-GDriveRetry -ArgsList @("mutate", "update", $hit.id, $f) | Out-Null
    } else {
      Write-Host "Uploading $leaf to $FolderId..."
      Invoke-GDriveRetry -ArgsList @("mutate", "upload", $f, "--parent", $FolderId) | Out-Null
    }
  }
  Write-Host "Sync complete. Drive folder: https://drive.google.com/drive/folders/$FolderId"
} else {
  $list = Invoke-GDriveRetry -ArgsList @("readonly", "ls", $FolderId, "--max", "100", "--json")
  Write-Host $list
}
