# Служебный сценарий Windows. Параметры передает проверивший их модуль Go.
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$prefix = $env:PL_ID
if ($prefix -notmatch '^Pingloom-[a-f0-9]{18}$') { throw 'Invalid policy ID' }
$game = "$prefix-game"
$background = "$prefix-limit"
$metric = 100 + [Convert]::ToInt32($prefix.Substring(9, 3), 16)

function Remove-PingloomPolicy([string]$Name) {
    $match = Get-NetQosPolicy -PolicyStore ActiveStore -ErrorAction Stop | Where-Object { $_.Name -eq $Name }
    if ($match) { Remove-NetQosPolicy -PolicyStore ActiveStore -Name $Name -Confirm:$false }
}

switch ($env:PL_TASK) {
    'begin' {
        $added = @()
        try {
            if ($env:PL_GAME) {
                New-NetQosPolicy -Name $game -PolicyStore ActiveStore -AppPathNameMatchCondition $env:PL_GAME -DSCPAction 46 | Out-Null
                $added += $game
            }
            if ($env:PL_BACK) {
                $bps = [uint64]$env:PL_RATE * 1000000
                New-NetQosPolicy -Name $background -PolicyStore ActiveStore -AppPathNameMatchCondition $env:PL_BACK -ThrottleRateActionBitsPerSecond $bps | Out-Null
                $added += $background
            }
        } catch {
            $cause = $_
            foreach ($name in $added) { Remove-PingloomPolicy $name }
            throw $cause
        }
    }
    'end' {
        try {
            if ($env:PL_GAME) { Remove-PingloomPolicy $game }
        } finally {
            if ($env:PL_BACK) { Remove-PingloomPolicy $background }
        }
    }
    'switch' {
        $dst = "$($env:PL_TARGET)/32"
        $idx = [int]$env:PL_ADAPTER
        $prior = Get-NetRoute -AddressFamily IPv4 -PolicyStore ActiveStore | Where-Object { $_.DestinationPrefix -eq $dst }
        if ($prior) { throw 'An explicit route already exists for this address' }
        $gateway = Get-NetRoute -AddressFamily IPv4 -InterfaceIndex $idx -DestinationPrefix '0.0.0.0/0' -PolicyStore ActiveStore |
            Where-Object { $_.NextHop -eq $env:PL_HOP }
        if (-not $gateway) { throw 'The backup gateway has changed' }
        New-NetRoute -DestinationPrefix $dst -InterfaceIndex $idx -NextHop $env:PL_HOP -RouteMetric $metric -PolicyStore ActiveStore | Out-Null
    }
    'restore' {
        $dst = "$($env:PL_TARGET)/32"
        $routes = Get-NetRoute -AddressFamily IPv4 -PolicyStore ActiveStore | Where-Object {
            $_.DestinationPrefix -eq $dst -and $_.InterfaceIndex -eq [int]$env:PL_ADAPTER -and
            $_.NextHop -eq $env:PL_HOP -and $_.RouteMetric -eq $metric
        }
        foreach ($route in $routes) { Remove-NetRoute -InputObject $route -Confirm:$false }
    }
    default { throw 'Unknown operation' }
}
