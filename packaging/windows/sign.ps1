# Copyright (C) 2026 Julio Torres
#
# This file is part of Doppler VPN.
#
# Doppler VPN is free software: you can redistribute it and/or modify
# it under the terms of the GNU General Public License as published by
# the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# Doppler VPN is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU General Public License for more details.
#
# You should have received a copy of the GNU General Public License
# along with Doppler VPN.  If not, see <https://www.gnu.org/licenses/>.

# Signs files with the code-signing certificate named by DOPPLER_SIGN_PFX.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File sign.ps1 <file>...
#
# DOPPLER_SIGN_PFX       path to the .pfx file. If it is not set, nothing is
#                        signed and the script succeeds (unsigned local build).
# DOPPLER_SIGN_PASS      password of the .pfx, if it has one.
# DOPPLER_SIGN_TIMESTAMP timestamp server (default: http://timestamp.digicert.com).
#
# Set-AuthenticodeSignature is used instead of signtool, so the Windows SDK is
# not needed. A certificate on a hardware token or a cloud signing service needs
# signtool instead.
param([Parameter(ValueFromRemainingArguments = $true)][string[]]$Files)

if (-not $env:DOPPLER_SIGN_PFX) {
    Write-Warning "DOPPLER_SIGN_PFX is not set: the files are not signed."
    exit 0
}
if (-not (Test-Path -LiteralPath $env:DOPPLER_SIGN_PFX)) {
    Write-Error "certificate not found: $($env:DOPPLER_SIGN_PFX)"
    exit 1
}
$flags = [System.Security.Cryptography.X509Certificates.X509KeyStorageFlags]::Exportable
$cert = New-Object System.Security.Cryptography.X509Certificates.X509Certificate2 -ArgumentList @(
    $env:DOPPLER_SIGN_PFX, [string]$env:DOPPLER_SIGN_PASS, $flags)
if (-not $cert.HasPrivateKey) {
    Write-Error "the certificate has no private key"
    exit 1
}
$ts = $env:DOPPLER_SIGN_TIMESTAMP
if (-not $ts) { $ts = 'http://timestamp.digicert.com' }

$failed = $false
foreach ($f in $Files) {
    $r = Set-AuthenticodeSignature -FilePath $f -Certificate $cert -HashAlgorithm SHA256 -TimestampServer $ts
    if ($r.Status -ne 'Valid') {
        Write-Error "${f}: signing failed: $($r.Status) $($r.StatusMessage)"
        $failed = $true
        continue
    }
    $v = Get-AuthenticodeSignature -FilePath $f
    Write-Output "${f}: $($v.Status), signed by $($v.SignerCertificate.Subject)"
}
if ($failed) { exit 1 }
