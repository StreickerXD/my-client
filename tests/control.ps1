# Kontrolle ohne MY Client: gleiche Tasten in ein nacktes Edge-Fenster. Zeigt, ob der Runner Zeichen überhaupt liefert.
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms, Microsoft.VisualBasic
Add-Type @'
using System; using System.Runtime.InteropServices;
public class N2 {
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint dx, uint dy, uint d, UIntPtr e);
}
'@
$srv = Start-Process python -ArgumentList "tests/control.py" -PassThru -WindowStyle Hidden
Start-Sleep -Seconds 2
$edge = "${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe"
$e = Start-Process $edge -ArgumentList "--app=http://127.0.0.1:8123/", "--user-data-dir=$env:RUNNER_TEMP\ctl", "--no-first-run", "--window-size=900,500", "--window-position=50,50" -PassThru
Start-Sleep -Seconds 15
$t = Invoke-RestMethod http://127.0.0.1:8123/t
Write-Host "Kontrolle Zustand: Fokus=$($t.hasFocus) rect=$($t.rect) screen=$($t.sx),$($t.sy) dpr=$($t.dpr)"
$x = [int]($t.sx + $t.rect[0] * $t.dpr); $y = [int]($t.sy + 90 + $t.rect[1] * $t.dpr)  # grobe Titelleisten-Höhe
[N2]::SetCursorPos($x, $y) | Out-Null; Start-Sleep -Milliseconds 300
[N2]::mouse_event(2,0,0,0,[UIntPtr]::Zero); [N2]::mouse_event(4,0,0,0,[UIntPtr]::Zero); Start-Sleep -Milliseconds 500
[System.Windows.Forms.SendKeys]::SendWait("sodium bäume"); Start-Sleep -Seconds 1
$t = Invoke-RestMethod http://127.0.0.1:8123/t
Write-Host "KONTROLLE Edge pur: Wert='$($t.val_q)' Fokus=$($t.hasFocus)"
Get-Process msedge -ErrorAction SilentlyContinue | Stop-Process -Force; Stop-Process -Id $srv.Id -Force
if ($t.val_q -ne 'sodium bäume') { throw "Runner liefert keine Zeichen an nacktes Edge" }
Write-Host "KONTROLLE OK"
