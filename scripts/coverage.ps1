param(
    [double]$Threshold = 70,
    [string]$Profile = "coverage.out"
)

$ErrorActionPreference = "Stop"

$exclude = '/proto/|/cmd/|/bootstrap$|/integration$'
$packages = & go list ./... | Where-Object { $_ -notmatch $exclude }
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

$coverpkg = $packages -join ','
& go test -count=1 "-coverpkg=$coverpkg" "-coverprofile=$Profile" ./...
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

$summary = & go tool cover "-func=$Profile" | Select-Object -Last 1
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}
Write-Host $summary

if ($summary -match 'total:\s+\(statements\)\s+([0-9.]+)%') {
    $coverage = [double]$Matches[1]
    if ($coverage -lt $Threshold) {
        Write-Error ("coverage {0}% is below threshold {1}%" -f $coverage, $Threshold)
        exit 1
    }
} else {
    Write-Error "failed to parse coverage summary: $summary"
    exit 1
}
