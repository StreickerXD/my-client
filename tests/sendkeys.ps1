# Echte Tastatureingabe per SendInput: Unicode-Zeichen (VK_PACKET) und virtuelle Tasten.
Add-Type @'
using System; using System.Runtime.InteropServices;
public class KB {
  [StructLayout(LayoutKind.Sequential)] public struct KEYBDINPUT { public ushort wVk, wScan; public uint dwFlags, time; public IntPtr extra; }
  [StructLayout(LayoutKind.Explicit)] public struct INPUT { [FieldOffset(0)] public uint type; [FieldOffset(8)] public KEYBDINPUT ki; }
  [DllImport("user32.dll", SetLastError=true)] public static extern uint SendInput(uint n, INPUT[] i, int size);
  static void Send(ushort vk, ushort scan, uint flags) {
    var i = new INPUT[1]; i[0].type = 1; i[0].ki.wVk = vk; i[0].ki.wScan = scan; i[0].ki.dwFlags = flags;
    SendInput(1, i, Marshal.SizeOf(typeof(INPUT)));
  }
  public static void Text(string s) { foreach (char c in s) { Send(0, c, 4); Send(0, c, 4 | 2); System.Threading.Thread.Sleep(30); } }
  public static void Key(ushort vk) { Send(vk, 0, 0); Send(vk, 0, 2); System.Threading.Thread.Sleep(30); }
  public static void Chord(ushort mod, ushort vk) { Send(mod, 0, 0); Send(vk, 0, 0); Send(vk, 0, 2); Send(mod, 0, 2); System.Threading.Thread.Sleep(50); }
}
'@
