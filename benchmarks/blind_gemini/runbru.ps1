param(
    [Parameter(Mandatory=$true)][string]$HostUrl
)
$ErrorActionPreference = "Continue"
$brunoDir = if ($env:REALWORLD_SPECS) { Join-Path $env:REALWORLD_SPECS "specs\api\bruno" } else { Join-Path (Resolve-Path "$PSScriptRoot\..\..") ".realworld_spec\specs\api\bruno" }
Push-Location $brunoDir
$folders = @("auth","profiles","articles","favorites","comments","tags","feed","pagination","errors-auth","errors-articles","errors-authorization","errors-comments","errors-profiles")
$totPassed = 0
$totTotal = 0
foreach ($f in $folders) {
    $out = & npx.cmd -y @usebruno/cli run $f --env local --env-var "host=$HostUrl" --sandbox safe 2>&1 | Out-String
    $reqLine = [string]($out -split "`r?`n" | Where-Object { $_ -match "Requests\s+" } | Select-Object -Last 1)
    $assLine = [string]($out -split "`r?`n" | Where-Object { $_ -match "Assertions\s+" } | Select-Object -Last 1)
    $cleanReq = ([string]($reqLine -replace '[^\x20-\x7E]', ' ' -replace '\s+', ' ')).Trim()
    $cleanAss = ([string]($assLine -replace '[^\x20-\x7E]', ' ' -replace '\s+', ' ')).Trim()
    if ($cleanReq -match "Requests\s+(\d+)\s+\((\d+)\s+Passed\)") {
        $t = [int]$Matches[1]; $p = [int]$Matches[2]
        $totPassed += $p; $totTotal += $t
    }
    Write-Output ("{0,-22} {1} | {2}" -f $f, $cleanReq, $cleanAss)
}
Write-Output ("TOTAL                  {0}/{1}" -f $totPassed, $totTotal)
Pop-Location
