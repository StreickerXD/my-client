# Echte Tastatureingaben (SendKeys/SendInput) ins native Fenster; Wert wird über das WebView2-Debugging (CDP) gelesen.
param([string]$Exe)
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
$env:WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS = "--remote-debugging-port=9222"
$app = Start-Process $Exe -PassThru
Start-Sleep -Seconds 20
$app.Refresh()
$hwnd = $app.MainWindowHandle
Write-Host "Fenster: '$($app.MainWindowTitle)' Handle $hwnd"
if ($hwnd -eq 0) { throw "kein natives Fenster" }

$tabs = $null
for ($i = 0; $i -lt 20 -and -not $tabs; $i++) {
  try { $tabs = Invoke-RestMethod http://127.0.0.1:9222/json } catch { Write-Host "CDP noch nicht erreichbar: $($_.Exception.Message)"; Start-Sleep -Seconds 2 }
}
if (-not $tabs) { throw "WebView2-Debugport nicht erreichbar" }
$ws = New-Object System.Net.WebSockets.ClientWebSocket
$ws.ConnectAsync([Uri]($tabs | Where-Object { $_.type -eq 'page' } | Select-Object -First 1).webSocketDebuggerUrl, [Threading.CancellationToken]::None).Wait()
$script:id = 0
function Cdp($method, $params = @{}) {
  $script:id++
  $msg = @{ id = $script:id; method = $method; params = $params } | ConvertTo-Json -Depth 6 -Compress
  $ws.SendAsync([ArraySegment[byte]][Text.Encoding]::UTF8.GetBytes($msg), 'Text', $true, [Threading.CancellationToken]::None).Wait()
  while ($true) {
    $buf = New-Object byte[] 262144; $sb = ''
    do { $r = $ws.ReceiveAsync([ArraySegment[byte]]$buf, [Threading.CancellationToken]::None).Result; $sb += [Text.Encoding]::UTF8.GetString($buf, 0, $r.Count) } until ($r.EndOfMessage)
    $o = $sb | ConvertFrom-Json
    if ($o.id -eq $script:id) { return $o.result }
  }
}
function Js($expr) { (Cdp 'Runtime.evaluate' @{ expression = $expr; returnByValue = $true }).result.value }

function Focus-App { [Native]::ShowWindow($hwnd, 9) | Out-Null; [Microsoft.VisualBasic.Interaction]::AppActivate($app.Id); Start-Sleep -Milliseconds 800 }
function Click-Element($sel) {
  $r = Js "(()=>{const e=document.querySelector('$sel');const b=e.getBoundingClientRect();return JSON.stringify({x:b.left+b.width/2,y:b.top+b.height/2,sx:window.screenX,sy:window.screenY,ow:window.outerWidth,iw:window.innerWidth,oh:window.outerHeight,ih:window.innerHeight,dpr:window.devicePixelRatio})})()" | ConvertFrom-Json
  $p = New-Object Native+POINT; $p.X = 0; $p.Y = 0
  [Native]::ClientToScreen($hwnd, [ref]$p) | Out-Null
  $x = [int]($p.X + $r.x * $r.dpr); $y = [int]($p.Y + $r.y * $r.dpr)
  [Native]::SetCursorPos($x, $y) | Out-Null; Start-Sleep -Milliseconds 200
  [Native]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero); [Native]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero); Start-Sleep -Milliseconds 400
}
$fail = @()
function Check($name, $sel, $keys, $expected) {
  Js "document.querySelector('$sel').value=''" | Out-Null
  Click-Element $sel
  [System.Windows.Forms.SendKeys]::SendWait($keys); Start-Sleep -Milliseconds 600
  $v = Js "document.querySelector('$sel').value"
  $ok = ($v -eq $expected)
  Write-Host ("{0,-40} erwartet '{1}' bekommen '{2}' -> {3}" -f $name, $expected, $v, $(if ($ok) { 'OK' } else { 'FEHLER' }))
  if (-not $ok) { $script:fail += $name }
}
# zur Suche wechseln
Js "document.querySelector('[data-t=find]').click()" | Out-Null; Start-Sleep -Seconds 2
Focus-App
Check 'Start: Tippen' '#q' 'sodium' 'sodium'
Check 'Umlaute' '#q' 'bäume über' 'bäume über'
[System.Windows.Forms.Clipboard]::SetText('Strg+V Test')
Click-Element '#q'; Js "document.querySelector('#q').value=''" | Out-Null
[System.Windows.Forms.SendKeys]::SendWait('^v'); Start-Sleep -Milliseconds 500
$v = Js "document.querySelector('#q').value"; Write-Host "Strg+V: '$v'"; if ($v -ne 'Strg+V Test') { $fail += 'Strg+V' }
# Minimieren / Wiederherstellen
[Native]::ShowWindow($hwnd, 6) | Out-Null; Start-Sleep -Seconds 1; Focus-App
Check 'Nach Minimieren' '#q' 'nach min' 'nach min'
# Fremdes Fenster aktivieren und zurück (Alt-Tab-Ersatz)
$n = Start-Process notepad -PassThru; Start-Sleep -Seconds 2
Focus-App
Check 'Nach Fensterwechsel' '#q' 'wechsel' 'wechsel'
Stop-Process -Id $n.Id -Force -ErrorAction SilentlyContinue
# Enter löst Suche aus
Js "window.__s=0;document.querySelector('#go').addEventListener('click',()=>window.__s++)" | Out-Null
Click-Element '#q'; [System.Windows.Forms.SendKeys]::SendWait('x{ENTER}'); Start-Sleep -Milliseconds 600
$s = Js "window.__s"; Write-Host "Enter-Suche ausgelöst: $s"; if ($s -lt 1) { $fail += 'Enter' }
# andere Textfelder: Einstellungen (Bereich per Klick)
$bmp = New-Object System.Drawing.Bitmap ([System.Windows.Forms.SystemInformation]::VirtualScreen.Width), ([System.Windows.Forms.SystemInformation]::VirtualScreen.Height)
[System.Drawing.Graphics]::FromImage($bmp).CopyFromScreen(0, 0, 0, 0, $bmp.Size); $bmp.Save("$PWD\input-screenshot.png")
Stop-Process -Id $app.Id -Force
if ($fail.Count) { throw "Eingabe-Fehler: $($fail -join ', ')" }
Write-Host "EINGABE-TEST OK"
