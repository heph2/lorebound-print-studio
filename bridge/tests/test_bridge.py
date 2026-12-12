"""Deterministic safety tests. No network, Bluetooth, USB, or upstream import required."""
import copy
from datetime import datetime, timedelta, timezone
import errno
import hashlib
import json
from pathlib import Path
import sys
import tempfile
import threading
from types import SimpleNamespace
import unittest
from unittest.mock import patch
import uuid

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from driver import Driver, StrictTransport
from lbs_bridge import AgentClient, default_config, read_config, save_config
from runtime import Journal, Runner, runner_lock
from validation import BridgeError, validate_cut

SELECTED = {'id': 'host-local-ble-uuid', 'name': 'CAMEO 5', 'transport': 'ble'}
BRIDGE = str(uuid.UUID(int=1))
NOW = datetime(2026, 12, 12, tzinfo=timezone.utc)


def cut_job():
    payload = {'schema_version': 1, 'project_id': 'project-one', 'revision': 2, 'cut_sheet': 1,
               'page_width_mm': 210, 'page_height_mm': 297, 'registration': False,
               'device': copy.deepcopy(SELECTED),
               'settings': {'speed': 3, 'force': 10, 'depth': 2, 'passes': 2,
                            'tool': 'autoblade', 'mat': 'cameo_12x12'},
               'paths': [[[10, 10], [50, 10], [50, 70], [10, 70], [10, 10]]]}
    result = {'id': str(uuid.UUID(int=2)), 'bridge_id': BRIDGE, 'kind': 'cut', 'status': 'claimed',
              'expires_at': (datetime.now(timezone.utc) + timedelta(days=1)).isoformat(),
              'device': copy.deepcopy(SELECTED), 'payload': payload}
    rehash(result)
    return result


def rehash(job):
    job['payload_json'] = json.dumps(job['payload'], separators=(',', ':'), allow_nan=True)
    job['payload_sha256'] = hashlib.sha256(job['payload_json'].encode()).hexdigest()


class ValidationTests(unittest.TestCase):
    def test_exact_raw_json_not_reencoded_hash(self):
        job = cut_job()
        job['payload_json'] = json.dumps(job['payload'], indent=2)
        job['payload_sha256'] = hashlib.sha256(job['payload_json'].encode()).hexdigest()
        self.assertEqual(validate_cut(job, SELECTED)['revision'], 2)
        job['payload_json'] += ' '
        with self.assertRaises(BridgeError):
            validate_cut(job, SELECTED)

    def test_invalid_plans(self):
        mutations = [lambda p: p.update(schema_version=True), lambda p: p.update(registration=True),
                     lambda p: p.update(page_width_mm=211), lambda p: p.update(extra='command'),
                     lambda p: p['settings'].update(force=34), lambda p: p['settings'].update(passes=0),
                     lambda p: p['settings'].update(tool='pen'), lambda p: p['settings'].update(speed=True),
                     lambda p: p['settings'].update(mat='no_mat'), lambda p: p.update(cut_sheet=0),
                     lambda p: p['paths'][0].__setitem__(1, [211, 2]),
                     lambda p: p['paths'][0].__setitem__(1, [float('nan'), 2]),
                     lambda p: p['paths'][0].__setitem__(1, [float('inf'), 2]),
                     lambda p: p['paths'][0].__setitem__(-1, [11, 10]),
                     lambda p: p.update(paths=p['paths'] * 10),
                     lambda p: p.update(paths=[[[0, 0]] * 1025])]
        for mutate in mutations:
            with self.subTest(mutation=mutate):
                job = cut_job()
                mutate(job['payload'])
                rehash(job)
                with self.assertRaises((BridgeError, ValueError)):
                    validate_cut(job, SELECTED)

    def test_expiry_duplicate_keys_payload_disagreement_and_device(self):
        job = cut_job()
        job['expires_at'] = NOW.isoformat()
        with self.assertRaises(BridgeError):
            validate_cut(job, SELECTED, now=NOW)
        job = cut_job()
        job['payload']['revision'] = 3
        with self.assertRaises(BridgeError):
            validate_cut(job, SELECTED)
        job = cut_job()
        other = dict(SELECTED, id='another-cutter')
        with self.assertRaises(BridgeError):
            validate_cut(job, other)
        job['payload_json'] = job['payload_json'].replace('"schema_version":1', '"schema_version":1,"schema_version":1')
        job['payload_sha256'] = hashlib.sha256(job['payload_json'].encode()).hexdigest()
        with self.assertRaises(BridgeError):
            validate_cut(job, SELECTED)


class API:
    def __init__(self):
        self.events = []
        self.polls = []
        self.fail_status = None
        self.remote_status = 'running'

    def call(self, method, path, body=None):
        if method == 'GET':
            return {'id': str(uuid.UUID(int=2)), 'bridge_id': BRIDGE, 'status': self.remote_status}
        if path.endswith('/poll'):
            self.polls.append(body)
            return {'bridge_id': BRIDGE, 'job': None}
        self.events.append(body)
        if body['status'] == self.fail_status:
            raise BridgeError('lost ACK')
        return {'id': str(uuid.UUID(int=2)), 'bridge_id': BRIDGE, 'status': body['status']}


class BlockingDevice:
    def __init__(self, fail=False):
        self.entered, self.release = threading.Event(), threading.Event()
        self.calls = 0
        self.fail = fail

    def execute(self, selected, payload, abort):
        self.calls += 1
        self.entered.set()
        if not self.release.wait(5):
            raise AssertionError('test did not release device seam')
        if self.fail:
            raise OSError('link lost after interaction')
        return {'model': 'Silhouette_Cameo5', 'firmware': 'CAMEO 5 V1.02', 'status': 'ready'}


class RuntimeTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.path = Path(self.temp.name) / 'journal.sqlite3'
        self.journal = Journal(self.path)
        self.api = API()
        self.driver = BlockingDevice()
        self.runner = Runner(self.api, self.driver, self.journal, BRIDGE, SELECTED, arm_seconds=300)

    def tearDown(self):
        self.driver.release.set()
        self.runner.pool.shutdown(wait=True)
        self.journal.close()
        self.temp.cleanup()

    def test_running_ack_required_and_never_replay(self):
        self.api.fail_status = 'running'
        self.runner.dispatch(cut_job())
        status, _, _ = self.runner.future.result(timeout=5)
        self.assertEqual(status, 'uncertain')
        self.assertEqual(self.driver.calls, 0)
        self.assertEqual(self.journal.pending()[0][1], 'uncertain')
        with self.assertRaises(BridgeError):
            self.runner.dispatch(cut_job())

    def test_heartbeat_continues_during_sdk_work(self):
        self.runner.dispatch(cut_job())
        self.assertTrue(self.driver.entered.wait(5))
        self.runner.tick()
        self.runner.tick()
        self.assertEqual(len(self.api.polls), 2)
        self.assertEqual(self.api.polls[-1]['busy_job'], str(uuid.UUID(int=2)))
        self.assertTrue(self.api.polls[-1]['armed'])
        self.driver.release.set()
        self.runner.future.result(timeout=5)
        self.runner.finish()
        self.assertEqual([e['status'] for e in self.api.events], ['running', 'completed'])
        self.assertEqual(self.journal.pending(), [])

    def test_post_interaction_failure_is_uncertain(self):
        self.driver.fail = True
        self.driver.release.set()
        self.runner.dispatch(cut_job())
        self.runner.future.result(timeout=5)
        self.runner.finish()
        self.assertEqual(self.api.events[-1]['status'], 'uncertain')
        self.assertIsNone(self.api.events[-1]['result'])

    def test_terminal_ack_loss_is_durable_uncertain(self):
        self.api.fail_status = 'completed'
        self.driver.release.set()
        self.runner.dispatch(cut_job())
        self.runner.future.result(timeout=5)
        with self.assertRaises(BridgeError):
            self.runner.finish()
        self.assertEqual(self.journal.pending()[0][1], 'uncertain')
        self.assertTrue(self.runner.stop.is_set())

    def test_interruption_after_worker_ready_still_reports_uncertain(self):
        self.driver.release.set()
        self.runner.dispatch(cut_job())
        self.runner.future.result(timeout=5)
        self.runner.abort.set()
        self.runner.finish()
        self.assertEqual(self.api.events[-1]['status'], 'uncertain')
        self.assertIsNone(self.api.events[-1]['result'])

    def test_expiry_during_running_ack_never_connects(self):
        job = cut_job()
        original_event = self.runner.event
        def acknowledge(job_id, status, message, result=None):
            reply = original_event(job_id, status, message, result)
            if status == 'running':
                job['expires_at'] = '2000-01-01T00:00:00Z'
            return reply
        self.runner.event = acknowledge
        self.runner.dispatch(job)
        self.runner.future.result(timeout=5)
        self.runner.finish()
        self.assertEqual(self.driver.calls, 0)
        self.assertEqual(self.api.events[-1]['status'], 'failed')

    def test_restart_recovers_without_device_call(self):
        self.journal.reserve(cut_job())
        self.journal.state(cut_job()['id'], 'interacting')
        self.journal.close()
        self.journal = Journal(self.path)
        self.runner.journal = self.journal
        self.runner.recover()
        self.assertEqual(self.driver.calls, 0)
        self.assertEqual(self.api.events[-1]['status'], 'uncertain')
        with self.assertRaises(BridgeError):
            self.journal.reserve(cut_job())

    def test_restart_reconciles_terminal_ack_without_resurrection(self):
        for status in ('completed', 'uncertain', 'failed'):
            with self.subTest(status=status):
                self.journal.reserve(cut_job())
                self.api.remote_status = status
                self.runner.recover()
                self.assertEqual(self.journal.pending(), [])
                self.assertEqual(self.driver.calls, 0)
                self.assertEqual(self.api.events, [])
                with self.assertRaises(BridgeError):
                    self.journal.reserve(cut_job())
                # Separate durable ledger for each independent terminal scenario.
                self.journal.close()
                self.path = self.path.with_name(status + '.sqlite3')
                self.journal = Journal(self.path)
                self.runner.journal = self.journal

    def test_readonly_and_mismatched_selection_never_connect(self):
        for selected, seconds in ((SELECTED, 0), (dict(SELECTED, id='wrong-device'), 300)):
            job = cut_job()
            job['id'] = str(uuid.uuid4())
            self.runner.selected = selected
            self.runner.deadline = self.runner.clock() + seconds
            # API seam must ACK this job ID, not the default fixture ID.
            self.runner.event = lambda *a, **k: None
            self.runner.dispatch(job)
        self.assertEqual(self.driver.calls, 0)

    def test_arm_window_expires_without_persistence(self):
        self.runner.clock = lambda: self.runner.deadline
        self.assertFalse(self.runner.armed())


class HardwareAdapterTests(unittest.TestCase):
    def sdk(self, actual=SELECTED['id'], firmware='CAMEO 5 V1.02', final='ready'):
        calls = []
        class Cutter:
            def __init__(self, **options):
                calls.append(('connect', options))
                self.transport = SimpleNamespace(identifier=actual, close=lambda: calls.append(('close',)))
                self.hardware = {'name': 'Silhouette_Cameo5'}
                self.plotted = False
            def get_version(self):
                return firmware
            def status(self):
                return final if self.plotted else 'ready'
            def get_tool_setup(self):
                return '2,0'
            def setup(self, **options):
                calls.append(('setup', options))
            def plot(self, **options):
                calls.append(('plot', options))
                self.plotted = True
            def wait_for_ready(self, **options):
                return self.status()
        return SimpleNamespace(SilhouetteCameo=Cutter, SILHOUETTE_CAMEO4_TOOL_AUTOBLADE=2), calls

    def test_wrong_physical_device_or_firmware_rejected_before_setup(self):
        for options in ({'actual': 'other-device'}, {'firmware': 'CAMEO 4 V1.02'}, {'firmware': 'CAMEO 5'}):
            sdk, calls = self.sdk(**options)
            with self.assertRaises(BridgeError):
                Driver(sdk).execute(SELECTED, cut_job()['payload'], threading.Event())
            self.assertFalse(any(c[0] in ('setup', 'plot') for c in calls))

    def test_non_ready_cannot_complete(self):
        sdk, _ = self.sdk(final='moving')
        with self.assertRaises(BridgeError):
            Driver(sdk).execute(SELECTED, cut_job()['payload'], threading.Event())

    def test_timeout_and_partial_writes_are_not_retried(self):
        for response in (0, 2, OSError(errno.ETIMEDOUT, 'timeout')):
            attempts = []
            def write(data, timeout):
                attempts.append(data)
                if isinstance(response, Exception):
                    raise response
                return response
            abort = threading.Event()
            transport = StrictTransport(SimpleNamespace(write_bytes=write), abort)
            with self.assertRaises(BridgeError):
                transport.write_bytes(b'command', 1000)
            self.assertTrue(abort.is_set())
            with self.assertRaises(BridgeError):
                transport.write_bytes(b'command', 1000)
            self.assertEqual(attempts, [b'command'])


class ConfigurationTests(unittest.TestCase):
    def test_existing_cli_directory_permissions_preserved(self):
        with tempfile.TemporaryDirectory() as directory:
            shared = Path(directory) / 'lorebound-studio'
            shared.mkdir(mode=0o755)
            shared.chmod(0o755)
            with patch.dict('os.environ', {'XDG_CONFIG_HOME': directory}):
                path = default_config()
                with runner_lock(path):
                    save_config(path, {'bridge_id': BRIDGE, 'bridge_token': 'private-secret'})
                self.assertEqual(read_config(path)['bridge_id'], BRIDGE)
            self.assertEqual(shared.stat().st_mode & 0o777, 0o755)
            self.assertEqual(path.parent.stat().st_mode & 0o777, 0o700)

    def test_private_storage_and_singleton(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'bridge.json'
            save_config(path, {'bridge_id': BRIDGE, 'bridge_token': 'private-secret'})
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            self.assertEqual(read_config(path)['bridge_id'], BRIDGE)
            with runner_lock(path):
                with self.assertRaises(BridgeError):
                    with runner_lock(path):
                        pass
            path.chmod(0o644)
            with self.assertRaises(BridgeError):
                read_config(path)

    def test_http_secrets_and_nonagent_use_refused(self):
        config = {'base_url': 'http://example.test', 'bridge_token': 'x' * 40}
        with self.assertRaises(BridgeError):
            AgentClient(config)
        config['base_url'] = 'http://localhost:8787'
        api = AgentClient(config)
        with self.assertRaises(BridgeError):
            api.call('POST', '/api/bridges', {})



if __name__ == '__main__':
    unittest.main()
