# Mini-Server für die Kontrolle: Seite mit Eingabefeld, meldet Werte zurück.
import http.server, json
state = {}
PAGE = b"""<!doctype html><meta charset=utf-8><title>Kontrolle</title><body style="margin:0"><input id=q style="font-size:30px;width:80%;margin:40px" autofocus>
<script>const post=o=>fetch('/r',{method:'POST',body:JSON.stringify(o)});
let ks='',kp=0,bi=0;q.addEventListener('input',e=>post({val_q:q.value}));addEventListener('keydown',e=>{ks=(ks+e.key).slice(-30);post({ks:ks})},true);addEventListener('keypress',e=>post({kp:++kp}),true);addEventListener('beforeinput',e=>post({bi:++bi}),true);
setInterval(()=>{const b=q.getBoundingClientRect();post({rect:[b.left+b.width/2,b.top+b.height/2],dpr:devicePixelRatio,sx:screenX,sy:screenY,hasFocus:document.hasFocus()})},300)</script>"""
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self):
        if self.path == '/t':
            b = json.dumps(state).encode()
        else:
            b = PAGE
        self.send_response(200); self.send_header('Content-Type', 'application/json' if self.path == '/t' else 'text/html'); self.end_headers(); self.wfile.write(b)
    def do_POST(self):
        n = int(self.headers.get('Content-Length', 0)); state.update(json.loads(self.rfile.read(n) or b'{}')); self.send_response(200); self.end_headers()
http.server.HTTPServer(('127.0.0.1', 8123), H).serve_forever()
