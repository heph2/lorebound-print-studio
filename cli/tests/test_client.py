import http.server
from pathlib import Path
import runpy
import tempfile
import threading
import unittest

client_module = runpy.run_path(str(Path(__file__).parents[1] / 'lbstudio.py'))
Client = client_module['Client']
ClientError = client_module['ClientError']


class TransportTests(unittest.TestCase):
    def server(self, respond):
        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                respond(self)

            def log_message(self, *args):
                pass
        server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(thread.join)
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        return 'http://127.0.0.1:' + str(server.server_port)

    def test_authentication_redirect_never_receives_credentials(self):
        leaked = []
        def destination(handler):
            leaked.append(dict(handler.headers))
            handler.send_response(200)
            handler.end_headers()
        target = self.server(destination)
        def redirect(handler):
            handler.send_response(302)
            handler.send_header('Location', target + '/api/health')
            handler.end_headers()
        source = self.server(redirect)
        client = Client(source, {'access_client_id': 'test-client', 'access_client_secret': 'test-secret'})
        with self.assertRaises(ClientError):
            client.call('GET', '/api/health')
        self.assertEqual(leaked, [])

    def test_truncated_download_keeps_previous_file_and_cleans_temporary(self):
        def truncated(handler):
            handler.send_response(200)
            handler.send_header('Content-Length', '100')
            handler.end_headers()
            handler.wfile.write(b'bad')
        url = self.server(truncated)
        with tempfile.TemporaryDirectory() as directory:
            destination = Path(directory) / 'backup.zip'
            destination.write_bytes(b'previous valid backup')
            with self.assertRaises(ClientError):
                Client(url).download('/api/backup', destination)
            self.assertEqual(destination.read_bytes(), b'previous valid backup')
            self.assertEqual(sorted(p.name for p in Path(directory).iterdir()), ['backup.zip'])


if __name__ == '__main__':
    unittest.main()
