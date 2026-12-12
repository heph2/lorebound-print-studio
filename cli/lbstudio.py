#!/usr/bin/env python3
"""Local operator client. Python 3.10+, standard library only."""
import argparse
import http.client
import json
import mimetypes
import os
from pathlib import Path
import secrets
import stat
import sys
import tempfile
import urllib.error
import urllib.parse
import urllib.request


class ClientError(Exception):
    pass


class NoRedirect(urllib.request.HTTPRedirectHandler):
    # Never forward Access credentials to a login page or another origin.
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Client:
    def __init__(self, base_url, config=None, timeout=120):
        config = config or {}
        parsed = urllib.parse.urlsplit(base_url)
        if (parsed.scheme not in ('http', 'https') or not parsed.hostname
                or parsed.username or parsed.password or parsed.query or parsed.fragment
                or parsed.path not in ('', '/')):
            raise ClientError('URL must be an HTTP(S) origin, without credentials or a path')
        self.base_url = base_url.rstrip('/')
        self.timeout = timeout
        self.headers = {'Accept': 'application/json'}
        client_id = config.get('access_client_id', '')
        client_secret = config.get('access_client_secret', '')
        token = config.get('access_token', '')
        if bool(client_id) != bool(client_secret):
            raise ClientError('Both Access client ID and client secret are required')
        if (client_id or token) and parsed.scheme != 'https' and parsed.hostname not in ('localhost', '127.0.0.1', '::1'):
            raise ClientError('Refusing to send credentials over non-local HTTP')
        if client_id:
            self.headers.update({'CF-Access-Client-Id': client_id, 'CF-Access-Client-Secret': client_secret})
        elif token:
            self.headers['Cookie'] = 'CF_Authorization=' + token
        self.opener = urllib.request.build_opener(NoRedirect())

    def open(self, method, path, body=None, content_type=None, accept=None):
        if not path.startswith('/api/') or urllib.parse.urlsplit(path).netloc or '\\' in path:
            raise ClientError('API path must start with /api/; absolute URLs are refused')
        headers = dict(self.headers)
        if content_type:
            headers['Content-Type'] = content_type
        if accept:
            headers['Accept'] = accept
        req = urllib.request.Request(self.base_url + path, data=body, headers=headers, method=method)
        try:
            return self.opener.open(req, timeout=self.timeout)
        except urllib.error.HTTPError as error:
            with error:
                if 300 <= error.code < 400:
                    raise ClientError('Authentication redirect refused; configure Cloudflare Access credentials') from None
                message = 'HTTP ' + str(error.code)
                if error.headers.get_content_type() == 'application/json':
                    try:
                        detail = json.loads(error.read())
                        message += ': ' + str(detail.get('message') or detail.get('code') or 'request failed')
                    except (ValueError, AttributeError):
                        pass
                raise ClientError(message) from None
        except (urllib.error.URLError, TimeoutError) as error:
            raise ClientError('Connection failed: ' + str(getattr(error, 'reason', error))) from None

    def call(self, method, path, payload=None):
        body = None if payload is None else json.dumps(payload).encode()
        with self.open(method, path, body, 'application/json' if body is not None else None) as response:
            data = response.read()
            if not data:
                return None
            if response.headers.get_content_type() != 'application/json':
                raise ClientError('Expected JSON; check URL and authentication')
            return json.loads(data)

    def upload(self, path, files):
        boundary = 'lbstudio-' + secrets.token_hex(16)
        chunks = []
        size = 0
        for filename in files:
            file = Path(filename)
            size += file.stat().st_size
            if size > 128 * 1024 * 1024:
                raise ClientError('Upload exceeds the server limit of 128 MiB')
            name = file.name.replace('"', '_').replace('\r', '_').replace('\n', '_')
            mime = mimetypes.guess_type(name)[0] or 'application/octet-stream'
            chunks += [('--' + boundary).encode() + b'\r\n',
                       ('Content-Disposition: form-data; name="files"; filename="' + name + '"\r\n').encode(),
                       ('Content-Type: ' + mime + '\r\n\r\n').encode(), file.read_bytes(), b'\r\n']
        chunks.append(('--' + boundary + '--\r\n').encode())
        with self.open('POST', path, b''.join(chunks), 'multipart/form-data; boundary=' + boundary) as response:
            return json.load(response)

    def download(self, path, destination, method='GET', payload=None):
        destination = Path(destination)
        body = None if payload is None else json.dumps(payload).encode()
        temporary = None
        try:
            with self.open(method, path, body, 'application/json' if body is not None else None) as response:
                with tempfile.NamedTemporaryFile(dir=destination.parent, prefix='.' + destination.name + '-', delete=False) as output:
                    temporary = Path(output.name)
                    received = 0
                    expected = response.headers.get('Content-Length')
                    while chunk := response.read(1024 * 1024):
                        output.write(chunk)
                        received += len(chunk)
                    if expected is not None and received != int(expected):
                        raise ClientError('Incomplete download; previous destination was preserved')
                    output.flush()
                    os.fsync(output.fileno())
            os.replace(temporary, destination)
            temporary = None
        finally:
            if temporary is not None:
                temporary.unlink(missing_ok=True)
        print('Saved ' + str(destination), file=sys.stderr)

    def wait(self, job):
        with self.open('GET', '/api/jobs/' + quote(job['id']) + '/events', accept='text/event-stream') as response:
            for line in response:
                if not line.startswith(b'data:'):
                    continue
                job = json.loads(line[5:].strip())
                print(f"{job['status']}: {job.get('progress', 0):.0%} {job.get('message', '')}", file=sys.stderr)
                if job['status'] == 'completed':
                    return job
                if job['status'] in ('failed', 'cancelled'):
                    raise ClientError(job.get('error') or job.get('message') or job['status'])
        raise ClientError('Event stream ended; inspect the job with jobs get ' + job['id'])


def quote(value):
    return urllib.parse.quote(value, safe='')


def project_path(project_id):
    return '/api/projects/' + quote(project_id)


def json_file(path):
    return json.load(sys.stdin) if path == '-' else json.loads(Path(path).read_text())


def load_config(path):
    path = Path(path).expanduser()
    if not path.exists():
        return {}
    config = json.loads(path.read_text())
    if any(config.get(key) for key in ('access_client_id', 'access_client_secret', 'access_token')):
        if stat.S_IMODE(path.stat().st_mode) & 0o077:
            raise ClientError('Credential file must be private: chmod 600 ' + str(path))
    return config


def parser():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--config', default=os.environ.get('LOREBOUND_STUDIO_CONFIG', str(Path(os.environ.get('XDG_CONFIG_HOME', '~/.config')).expanduser() / 'lorebound-studio/cli.json')))
    p.add_argument('--url', help='Override the API origin')
    p.add_argument('--timeout', type=float, default=120, help='Socket timeout in seconds (default: 120)')
    commands = p.add_subparsers(dest='command', required=True)
    for name in ('health', 'profiles'):
        commands.add_parser(name)
    projects = commands.add_parser('projects').add_subparsers(dest='action', required=True)
    projects.add_parser('list')
    projects.add_parser('create').add_argument('name')
    for name in ('get', 'archive', 'duplicate', 'update', 'set'):
        command = projects.add_parser(name)
        command.add_argument('id')
        if name == 'update':
            command.add_argument('--file', required=True, help='Full project JSON including its revision; - for stdin')
        if name == 'set':
            command.add_argument('--dpi', type=int)
            workflow = command.add_mutually_exclusive_group()
            workflow.add_argument('--registration', help='Reference ID, or none')
            workflow.add_argument('--jig', help='Pre-cut jig profile ID, or none for normal A4')
    commands.add_parser('jigs', help='List measured pre-cut fixture profiles')
    assets = commands.add_parser('assets').add_subparsers(dest='action', required=True)
    assets.add_parser('list')
    assets.add_parser('upload').add_argument('files', nargs='+')
    for name in ('import', 'sample', 'layout', 'preflight', 'backup', 'export'):
        command = commands.add_parser(name)
        command.add_argument('id')
        if name == 'import':
            command.add_argument('files', nargs='+')
        if name == 'backup':
            command.add_argument('output')
        if name == 'export':
            command.add_argument('--output', help='Download completed export to this path')
            command.add_argument('--no-wait', action='store_true')
    commands.add_parser('restore').add_argument('file')
    jobs = commands.add_parser('jobs').add_subparsers(dest='action', required=True)
    for name in ('get', 'cancel', 'download'):
        command = jobs.add_parser(name)
        command.add_argument('id')
        if name == 'download':
            command.add_argument('output')
    raw = commands.add_parser('api', help='Call any existing JSON API endpoint')
    raw.add_argument('method', choices=['GET', 'POST', 'PATCH', 'PUT', 'DELETE'])
    raw.add_argument('path')
    source = raw.add_mutually_exclusive_group()
    source.add_argument('--json', help='JSON request body')
    source.add_argument('--file', help='JSON file; - for stdin')
    raw.add_argument('--output', help='Stream binary response to a file')
    return p


def run(client, args):
    command = args.command
    if command in ('health', 'profiles'):
        return client.call('GET', '/api/health' if command == 'health' else '/api/registration-profiles')
    if command == 'jigs':
        return client.call('GET', '/api/jig-profiles')
    if command == 'projects':
        action = args.action
        if action == 'list':
            return client.call('GET', '/api/projects')
        if action == 'create':
            return client.call('POST', '/api/projects', {'name': args.name})
        path = project_path(args.id)
        if action == 'get':
            return client.call('GET', path)
        if action == 'archive':
            return client.call('DELETE', path)
        if action == 'duplicate':
            return client.call('POST', path + '/duplicate')
        if action == 'update':
            project = json_file(args.file)
            if project.get('id') != args.id:
                raise ClientError('Project ID differs from the JSON file')
        else:
            if args.dpi is None and args.registration is None and args.jig is None:
                raise ClientError('Specify --dpi, --registration or --jig')
            project = client.call('GET', path)
            if args.dpi is not None:
                project['dpi'] = args.dpi
            if args.jig is not None:
                selected = '' if args.jig == 'none' else args.jig
                reference = None
                if selected:
                    reference = next((r for r in client.call('GET', '/api/jig-profiles') if r['id'] == selected), None)
                    if reference is None:
                        raise ClientError('Unknown jig profile')
                project['profile'].update({
                    'id': selected or 'a4-draft',
                    'jig': selected, 'registration': '', 'verified': False,
                    'name': reference['name'] if reference else 'A4 · bozza senza crocini',
                    'version': reference['version'] if reference else 1,
                    'page_width': reference['page_width'] if reference else 210000,
                    'page_height': reference['page_height'] if reference else 297000,
                    'margin': 0 if reference else 5000,
                    'gap': 0 if reference else 3000, 'exclusions': [],
                })
                project['front_offset'] = {'x': 0, 'y': 0}
                project['back_offset'] = {'x': 0, 'y': 0}
                if reference:
                    project['geometry'].update({
                        'width': reference['card_width'], 'height': reference['card_height'], 'bleed': 0,
                    })
                    half = min(reference['card_width'], reference['card_height']) // 2
                    project['geometry']['radius'] = min(project['geometry']['radius'], half)
                    project['geometry']['safe'] = min(project['geometry']['safe'], half - 1)
            if args.registration is not None:
                selected = '' if args.registration == 'none' else args.registration
                if selected:
                    reference = next((r for r in client.call('GET', '/api/registration-profiles') if r['id'] == selected), None)
                    if reference is None:
                        raise ClientError('Unknown registration reference')
                    project['profile']['jig'] = ''
                    project['profile'].update({key: reference[key] for key in ('name', 'page_width', 'page_height')})
                project['profile']['registration'] = selected
        return client.call('PATCH', path, project)
    if command == 'assets':
        return client.call('GET', '/api/assets') if args.action == 'list' else client.upload('/api/assets', args.files)
    if command in ('import', 'sample', 'layout', 'preflight', 'export'):
        project = client.call('GET', project_path(args.id))
        if command in ('import', 'sample'):
            path = project_path(args.id) + ('/imports' if command == 'import' else '/sample') + '?revision=' + str(project['revision'])
            return client.upload(path, args.files) if command == 'import' else client.call('POST', path)
        if command in ('layout', 'preflight'):
            return client.call('POST', '/api/' + command, project)
        if args.no_wait and args.output:
            raise ClientError('--output cannot be combined with --no-wait')
        job = client.call('POST', '/api/exports', {'project_id': args.id, 'revision': project['revision'], 'draft': True})
        if not args.no_wait:
            job = client.wait(job)
            if args.output:
                client.download('/api/jobs/' + quote(job['id']) + '/download', args.output)
        return job
    if command == 'backup':
        return client.download(project_path(args.id) + '/backup', args.output)
    if command == 'restore':
        return client.upload('/api/restore', [args.file])
    if command == 'jobs':
        path = '/api/jobs/' + quote(args.id)
        if args.action == 'download':
            return client.download(path + '/download', args.output)
        return client.call('POST' if args.action == 'cancel' else 'GET', path + ('/cancel' if args.action == 'cancel' else ''))
    payload = json_file(args.file) if args.file else json.loads(args.json) if args.json is not None else None
    if args.output:
        return client.download(args.path, args.output, args.method, payload)
    return client.call(args.method, args.path, payload)


def main(argv=None):
    args = parser().parse_args(argv)
    try:
        if args.timeout <= 0:
            raise ClientError('--timeout must be positive')
        config = load_config(args.config)
        for field, variable in [('access_client_id', 'CF_ACCESS_CLIENT_ID'), ('access_client_secret', 'CF_ACCESS_CLIENT_SECRET'), ('access_token', 'CF_ACCESS_TOKEN')]:
            if variable in os.environ:
                config[field] = os.environ[variable]
        client = Client(args.url or os.environ.get('LOREBOUND_STUDIO_URL') or config.get('base_url', 'https://studio.lorebound.shop'), config, args.timeout)
        result = run(client, args)
        if result is not None:
            print(json.dumps(result, ensure_ascii=False, indent=2))
        return 0
    except (ClientError, OSError, ValueError, TypeError, KeyError, http.client.HTTPException) as error:
        print('lbstudio: ' + str(error), file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print('Interrupted; an already submitted export keeps running. Use jobs cancel to stop it.', file=sys.stderr)
        return 130


if __name__ == '__main__':
    sys.exit(main())
