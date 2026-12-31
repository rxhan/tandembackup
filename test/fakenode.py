# Nachgestellter Node für die Update-Tests: koppeln, melden, Pakete ausliefern.
# Aufruf: fakenode.py <ordner mit paketen> <zertifikat> <schlüssel> <angebotene version>
import http.server, json, os, ssl, sys

ordner, cert, key, version = sys.argv[1:5]

class Node(http.server.BaseHTTPRequestHandler):
    def antworte(self, code, daten):
        self.send_response(code); self.send_header("Content-Length", str(len(daten))); self.end_headers(); self.wfile.write(daten)
    def do_GET(self):
        n = os.path.basename(self.path)
        p = os.path.join(ordner, n)
        if self.path == "/download/" + n and os.path.isfile(p):
            print("geladen", n, flush=True)
            return self.antworte(200, open(p, "rb").read())
        self.antworte(200 if self.path == "/healthz" else 404, b"{}")
    def do_POST(self):
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        a = {"id": "g1", "token": "t", "repo": "0123456789abcdef"} if self.path == "/agent/koppeln" else {"aufbewahrung": "1y", "agent_version": version}
        self.antworte(200, json.dumps(a).encode())
    def log_message(self, *a): pass

s = http.server.ThreadingHTTPServer(("127.0.0.1", 8443), Node)
c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); c.load_cert_chain(cert, key)
s.socket = c.wrap_socket(s.socket, server_side=True)
s.serve_forever()
