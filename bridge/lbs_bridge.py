#!/usr/bin/env python3
"""Outbound-only local Cameo bridge. No listener and no automatic mat loading/ejection."""
import argparse
import getpass
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import threading
import urllib.parse

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'cli'))
from lbstudio import Client, ClientError, load_config
from driver import DRIVER_REVISION, Driver, load_sdk
from runtime import Journal, Runner, STOP_GUIDANCE, private_directory, private_file, runner_lock
from validation import BridgeError, device, identifier, require


class AgentClient(Client):
    def __init__(self, config):
        url = config.get('base_url', '')
        origin = urllib.parse.urlsplit(url)
        require(origin.scheme == 'https' or (origin.scheme == 'http' and origin.hostname in
                ('localhost', '127.0.0.1', '::1')), 'Bridge bearer requires HTTPS except on loopback')
        # Only an authorized user's Access session; never a service-token bypass.
        super().__init__(url, {'access_token': os.environ.get('CF_ACCESS_TOKEN') or config.get('access_token', '')}, timeout=10)
        token = config.get('bridge_token')
        require(type(token) is str and 16 <= len(token) <= 1024 and not any(c.isspace() for c in token), 'Invalid bridge bearer')
        self.headers['Authorization'] = 'Bearer ' + token

    def call(self, method, path, payload=None):
        job_path = path.removeprefix('/api/bridge-agent/jobs/')
        read_job = method == 'GET' and job_path != path and '/' not in job_path
        if read_job:
            identifier(job_path)
        require(read_job or (method == 'POST' and (path == '/api/bridge-agent/poll' or
                (path.startswith('/api/bridge-agent/jobs/') and path.endswith('/events')))),
                'Bridge credential is restricted to agent endpoints')
        try:
            return super().call(method, path, payload)
        except Exception:
            # Never render an untrusted server response, URL error, or credential-bearing request.
            raise BridgeError('Agent request failed; check connectivity, Access session and pairing') from None


def default_config():
    return Path(os.environ.get('XDG_CONFIG_HOME', Path.home() / '.config')) / 'lorebound-studio' / 'bridge' / 'config.json'


def read_config(path):
    private_file(path)
    config = load_config(path)
    require(type(config) is dict, 'Invalid bridge configuration')
    identifier(config.get('bridge_id'))
    return config


def secret_file(path):
    return private_file(path).read_text().strip()


def save_config(path, config):
    path = Path(path).expanduser().absolute()
    private_directory(path.parent)
    if path.exists() or path.is_symlink():
        private_file(path)
    temporary = None
    try:
        with tempfile.NamedTemporaryFile(mode='w', dir=path.parent, prefix='.bridge-', delete=False) as handle:
            temporary = Path(handle.name)
            os.chmod(temporary, 0o600)
            json.dump(config, handle)
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(temporary, path)
        temporary = None
        fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    finally:
        if temporary is not None:
            temporary.unlink(missing_ok=True)


def selected_device(args, config, required=False):
    saved = config.get('device')
    if args.device:
        selected = {'id': args.device, 'name': '', 'transport': args.transport or 'ble'}
    elif saved:
        selected = dict(saved)
        if args.transport:
            selected['transport'] = args.transport
    else:
        require(not required, 'Select --device explicitly (scan first); no automatic device selection')
        return None
    return device(selected)


def pair(args):
    config = {'base_url': args.url, 'bridge_id': identifier(args.bridge_id),
              'bridge_token': secret_file(args.token_file) if args.token_file else getpass.getpass('One-time bridge token: ')}
    access = os.environ.get('CF_ACCESS_TOKEN', '')
    if args.access_session:
        access = getpass.getpass('Authorized Cloudflare Access session JWT: ').strip()
    elif args.cloudflared:
        try:
            access = subprocess.run(['cloudflared', 'access', 'token', '-app=' + args.url],
                                    check=True, capture_output=True, text=True, timeout=60).stdout.strip()
        except (OSError, subprocess.SubprocessError):
            raise BridgeError('cloudflared could not obtain the authorized Access session') from None
    if access:
        require(not any(c.isspace() for c in access), 'Invalid Access session')
        config['access_token'] = access
    selected = selected_device(args, {}, required=False)
    if selected:
        config['device'] = selected
    api = AgentClient(config)
    response = api.call('POST', '/api/bridge-agent/poll', {'armed': False, 'busy_job': '', 'device': selected})
    require(response.get('bridge_id') == config['bridge_id'], 'Token belongs to another bridge')
    # Pairing poll can claim a previously queued scan/probe. Do not lose that claim silently:
    # retain it as uncertain locally and explicitly report no device interaction.
    claimed = response.get('job')
    save_config(args.config, config)
    if claimed is not None:
        with_journal = Journal(str(args.config) + '.' + config['bridge_id'] + '.journal.sqlite3')
        try:
            with_journal.reserve(claimed)
            runner = Runner(api, None, with_journal, config['bridge_id'], selected)
            try:
                runner.event(claimed['id'], 'failed', 'Pairing only; no SDK interaction occurred')
                with_journal.state(claimed['id'], 'failed', reported=True)
            finally:
                runner.pool.shutdown(wait=True)
        finally:
            with_journal.close()
    print('Paired; token saved privately. Cutting remains disabled until a bounded --allow-cut run.')


def parser():
    result = argparse.ArgumentParser(description=__doc__, epilog=STOP_GUIDANCE)
    result.add_argument('--config', type=Path, default=default_config(), help='Private 0600 bridge configuration')
    result.add_argument('--driver-path', help='Pinned upstream checkout or directory with DRIVER_REVISION marker')
    commands = result.add_subparsers(dest='command', required=True)
    pairing = commands.add_parser('pair', help='Save the one-time UI token using hidden input')
    pairing.add_argument('--url', required=True, help='HTTPS LBS origin')
    pairing.add_argument('--bridge-id', required=True)
    pairing.add_argument('--token-file', type=Path, help='Read token from an owned 0600 file, not process arguments')
    sessions = pairing.add_mutually_exclusive_group()
    sessions.add_argument('--access-session', action='store_true', help='Prompt privately for authorized Access session JWT')
    sessions.add_argument('--cloudflared', action='store_true', help='Read current authorized session using cloudflared access token')
    scan = commands.add_parser('scan', help='Explicit discovery only; does not connect or cut')
    scan.add_argument('--transport', choices=('ble', 'bluetooth'), default='ble', help='BLE default; bluetooth explicitly uses paired RFCOMM')
    probe = commands.add_parser('probe', help='Explicit connection/status; BLE handshake may initialize/reset (not motion-guaranteed passive)')
    doctor = commands.add_parser('doctor', help='Check local dependencies/configuration without scanning or connecting')
    run = commands.add_parser('run', help='Outbound polling; read-only by default; no job replay')
    run.add_argument('--allow-cut', action='store_true', help='Arm new cut jobs for this invocation only')
    run.add_argument('--arm-seconds', type=int, default=300, help='Arming window, 1..900 seconds, only with --allow-cut')
    for sub in (pairing, probe, run):
        sub.add_argument('--device', help='Exact host-local BLE identifier or explicitly paired RFCOMM MAC')
        sub.add_argument('--transport', choices=('ble', 'bluetooth'), help='BLE default for explicit device')
    return result


def main(argv=None):
    args = parser().parse_args(argv)
    args.config = args.config.expanduser().absolute()
    os.umask(0o077)
    try:
        if args.command == 'pair':
            with runner_lock(args.config):
                pair(args)
            return 0
        config = read_config(args.config) if args.config.exists() else {}
        sdk = load_sdk(args.driver_path)
        if args.command == 'doctor':
            print(json.dumps({'driver_revision': DRIVER_REVISION, 'ble_available': sdk.BLETransport.is_available(),
                              'rfcomm_available': sdk.BluetoothTransport.is_available(), 'paired': bool(config),
                              'device': config.get('device'), 'network_tested': False, 'hardware_tested': False}))
            return 0
        driver = Driver(sdk)
        with runner_lock(args.config):
            if args.command == 'scan':
                print(json.dumps(driver.scan(args.transport)))
                return 0
            selected = selected_device(args, config, required=args.command == 'probe' or args.allow_cut)
            if args.command == 'probe':
                print('BLE connection may initialize/reset the session. ' + STOP_GUIDANCE, file=sys.stderr)
                print(json.dumps(driver.execute(selected, None, threading.Event())))
                return 0
            require(bool(config), 'Pair this bridge before running')
            require(1 <= args.arm_seconds <= 900, '--arm-seconds must be between 1 and 900')
            api = AgentClient(config)
            journal = Journal(str(args.config) + '.' + config['bridge_id'] + '.journal.sqlite3')
            runner = Runner(api, driver, journal, config['bridge_id'], selected,
                            arm_seconds=args.arm_seconds if args.allow_cut else 0)
            def stop(signum, frame):
                runner.stop.set()
                runner.abort.set()
            signal.signal(signal.SIGTERM, stop)
            print(('Cut-enabled bounded session. ' if args.allow_cut else 'Read-only session. ') + STOP_GUIDANCE, file=sys.stderr)
            try:
                runner.run()
            finally:
                journal.close()
        return 0
    except (BridgeError, ClientError) as error:
        print(str(error), file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print(STOP_GUIDANCE, file=sys.stderr)
        return 130
    except Exception:
        print('Bridge failed; inspect private configuration/dependencies and device state. ' + STOP_GUIDANCE, file=sys.stderr)
        return 1


if __name__ == '__main__':
    raise SystemExit(main())
