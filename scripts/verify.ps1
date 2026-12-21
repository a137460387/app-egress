# 用法: powershell -File scripts/verify.ps1 [-Port 1080]
param([int]$Port = 1080)
$direct = (curl.exe -s --max-time 15 https://ip.sb).Trim()
$proxy  = (curl.exe -s --max-time 20 --socks5-hostname "127.0.0.1:$Port" https://ip.sb).Trim()
Write-Host "direct(WiFi) = $direct"
Write-Host "proxy(phone) = $proxy"
if (-not $direct -or -not $proxy) { Write-Error "empty response"; exit 1 }
if ($direct -eq $proxy) { Write-Error "SAME egress - split not working"; exit 1 }
Write-Host "OK: egress split verified"
