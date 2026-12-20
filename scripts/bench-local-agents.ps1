param(
  [string]$Agent = "opencode", # opencode | claude
  [string]$Model = "qwen3.5-coder:latest",
  [string]$TasksDir = "evals/tasks",
  [string]$Only = "demo-fixadd,demo-fixsub,demo-add-file,demo-edit-greet,t01-pagination,t02-nilconfig",
  [string]$Out = ""
)
$ErrorActionPreference = "Continue"
$ids = $Only.Split(",") | ForEach-Object { $_.Trim() } | Where-Object { $_ }
$results = @()
foreach ($id in $ids) {
  $taskDir = Join-Path $TasksDir $id
  $meta = Get-Content (Join-Path $taskDir "task.yaml") -Raw
  $goal = ([regex]::Match($meta, '(?m)^goal:\s*(.+)$')).Groups[1].Value.Trim()
  $checker = ([regex]::Match($meta, '(?m)^checker:\s*(.+)$')).Groups[1].Value.Trim()
  if (-not $checker) { $checker = "go test ./..." }
  $work = Join-Path $env:TEMP ("bench-" + $Agent + "-" + $id + "-" + [Guid]::NewGuid().ToString("N").Substring(0,8))
  New-Item -ItemType Directory -Force -Path $work | Out-Null
  Copy-Item -Recurse (Join-Path $taskDir "repo\*") $work
  $start = Get-Date
  $agentOut = ""
  $exitCode = -1
  Push-Location $work
  try {
    if ($Agent -eq "opencode") {
      $agentOut = & opencode run --format json --model "ollama/$Model" --auto $goal 2>&1 | Out-String
      $exitCode = $LASTEXITCODE
    } elseif ($Agent -eq "claude") {
      $env:ANTHROPIC_BASE_URL = "http://localhost:11434"
      $env:ANTHROPIC_API_KEY = "ollama"
      $agentOut = & claude -p --dangerously-skip-permissions --output-format json --model $Model $goal 2>&1 | Out-String
      $exitCode = $LASTEXITCODE
      Remove-Item Env:ANTHROPIC_BASE_URL -ErrorAction SilentlyContinue
      Remove-Item Env:ANTHROPIC_API_KEY -ErrorAction SilentlyContinue
    } else {
      throw "unknown agent $Agent"
    }
  } catch {
    $agentOut = $_.ToString()
  } finally {
    Pop-Location
  }
  $dur = ((Get-Date) - $start).TotalSeconds
  # run checker
  $checkOut = ""
  $checkExit = -1
  Push-Location $work
  try {
    $checkOut = cmd /c $checker 2>&1 | Out-String
    $checkExit = $LASTEXITCODE
  } finally {
    Pop-Location
  }
  $pass = ($checkExit -eq 0)
  $row = [ordered]@{
    id = $id
    agent = $Agent
    model = $Model
    pass = $pass
    duration_s = [math]::Round($dur,1)
    agent_exit = $exitCode
    checker_exit = $checkExit
    checker_tail = (($checkOut -split "`n") | Select-Object -Last 10) -join "`n"
  }
  $results += [pscustomobject]$row
  Write-Host ("[{0}] {1} pass={2} dur={3}s checker_exit={4}" -f $Agent,$id,$pass,[math]::Round($dur,1),$checkExit)
}
$report = [ordered]@{ agent=$Agent; model=$Model; generated_at=(Get-Date -Format "yyyy-MM-ddTHH:mm:ssK"); results=$results }
$json = $report | ConvertTo-Json -Depth 6
if ($Out) { $json | Set-Content -Path $Out -Encoding UTF8 }
$json
