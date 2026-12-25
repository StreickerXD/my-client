# Echte Tastatureingaben (SendKeys/SendInput) ins native Fenster; Wert wird über das WebView2-Debugging (CDP) gelesen.
param([string]$Exe, [switch]$EdgeMode)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms, System.Drawing, Microsoft.VisualBasic
Add-Type @'
using System; using System.Runtime.InteropServices;
public class Native {
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint dx, uint dy, uint d, UIntPtr e);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int c);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h, ref POINT p);
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  [StructLayout(LayoutKind.Sequential)] public struct POINT { public int X, Y; }
}
'@
$env:HCC_TEST = "1"
$app = Start-Process $Exe -PassThru
Start-Sleep -Seconds $(if ($EdgeMode) { 50 } else { 20 })
$app.Refresh()
if ($EdgeMode) { $e = Get-Process msedge -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } | Select-Object -First 1; $app = $e }
$hwnd = $app.MainWindowHandle
Write-Host "Fenster: '$($app.MainWindowTitle)' Handle $hwnd"
if ($hwnd -eq 0) { throw "kein natives Fenster" }
function T() { Invoke-RestMethod http://127.0.0.1:47831/api/_t/get }
function Focus-App { [Native]::ShowWindow($hwnd, 9) | Out-Null; [Microsoft.VisualBasic.Interaction]::AppActivate($app.Id); Start-Sleep -Milliseconds 800 }
function Click-Element($sel) {
  $t = T
  $pt = $t.rects.$sel
  if (-not $pt) { throw "Element $sel nicht gemeldet" }
  $p = New-Object Native+POINT; $p.X = 0; $p.Y = 0
  [Native]::ClientToScreen($hwnd, [ref]$p) | Out-Null
  $x = [int]($p.X + $pt[0] * $t.dpr); $y = [int]($p.Y + $pt[1] * $t.dpr)
  [Native]::SetCursorPos($x, $y) | Out-Null; Start-Sleep -Milliseconds 200
  [Native]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero); [Native]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero); Start-Sleep -Milliseconds 500
}
$fail = @()
function Report($name, $ok, $detail) {
  Write-Host ("{0,-34} {1}  {2}" -f $name, $(if ($ok) { 'OK' } else { 'FEHLER' }), $detail)
  if (-not $ok) { $script:fail += $name }
}
function Clear-Q { Click-Element '#q'; [System.Windows.Forms.SendKeys]::SendWait('{END}{BACKSPACE 40}'); Start-Sleep -Milliseconds 300 }
function Check($name, $keys, $expected) {
  Clear-Q
  [System.Windows.Forms.SendKeys]::SendWait($keys); Start-Sleep -Milliseconds 700
  $t = T
  Report $name ($t.val_q -eq $expected) ("erwartet '$expected' bekommen '$($t.val_q)' | Fokus=$($t.hasFocus) aktiv=$($t.active) keydown='$($t.ks)' keypress=$($t.kp) beforeinput=$($t.bi)")
}
Focus-App
$t = T; Write-Host "Zustand nach Start: Fokus=$($t.hasFocus) aktiv='$($t.active)' sichtbar=$($t.vis)"
# Tab "Mods finden" per echtem Mausklick
Click-Element '[data-t=find]'; Start-Sleep -Seconds 2
Check 'Tippen nach Start' 'sodium' 'sodium'
Check 'Umlaute' 'bäume über' 'bäume über'
[System.Windows.Forms.Clipboard]::SetText('Strg+V Test')
Clear-Q; [System.Windows.Forms.SendKeys]::SendWait('^v'); Start-Sleep -Milliseconds 600
$t = T; Report 'Strg+V' ($t.val_q -eq 'Strg+V Test') "bekommen '$($t.val_q)'"
[Native]::ShowWindow($hwnd, 6) | Out-Null; Start-Sleep -Seconds 1; Focus-App
Check 'Nach Minimieren' 'nach min' 'nach min'
$n = Start-Process notepad -PassThru; Start-Sleep -Seconds 2
Focus-App
Check 'Nach Fensterwechsel' 'wechsel' 'wechsel'
Stop-Process -Id $n.Id -Force -ErrorAction SilentlyContinue
# Eine Zeichen tippen und Enter (löst Suche aus, Feld bleibt benutzbar)
Clear-Q; [System.Windows.Forms.SendKeys]::SendWait('x{ENTER}'); Start-Sleep -Seconds 2
$t = T; Report 'Enter' ($t.lastKey -eq 'Enter') "letzte Taste '$($t.lastKey)'"
Check 'Tippen nach Suche' 'nochmal' 'nochmal'
# Einstellungen-Tab und zurück, dann wieder tippen
Click-Element '[data-t=set]'; Start-Sleep -Seconds 1
Click-Element '[data-t=find]'; Start-Sleep -Seconds 2
Check 'Tippen nach Tab-Wechsel' 'zurueck' 'zurueck'
$bmp = New-Object System.Drawing.Bitmap ([System.Windows.Forms.SystemInformation]::VirtualScreen.Width), ([System.Windows.Forms.SystemInformation]::VirtualScreen.Height)
[System.Drawing.Graphics]::FromImage($bmp).CopyFromScreen(0, 0, 0, 0, $bmp.Size); $bmp.Save("$PWD\input-screenshot.png")
Stop-Process -Id $app.Id -Force -ErrorAction SilentlyContinue
if ($fail.Count) { throw "Eingabe-Fehler: $($fail -join ', ')" }
Write-Host "EINGABE-TEST OK"
