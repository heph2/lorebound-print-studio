"""Private durable at-most-once job ledger and outbound polling worker."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
import fcntl
import json
import os
from pathlib import Path
import sqlite3
import stat
import threading
import time

from validation import BridgeError, device, identifier, require, same_device, validate_cut

STOP_GUIDANCE = 'Use the cutter hardware Pause/Cancel button to stop buffered motion; queued cancellation is not an emergency stop.'


def private_file(path):
    path = Path(path).expanduser()
    require(not path.is_symlink(), 'Private file must not be a symbolic link')
    info = path.stat()
    require(stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid() and stat.S_IMODE(info.st_mode) == 0o600,
            'Private file must be owned by this user with mode 0600')
    return path


def private_directory(path):
    path = Path(path)
    path.mkdir(mode=0o700, parents=True, exist_ok=True)
    require(not path.is_symlink() and path.stat().st_uid == os.getuid() and
            not stat.S_IMODE(path.stat().st_mode) & 0o077, 'Bridge directory must be private (0700)')


@contextmanager
def runner_lock(config_path):
    path = Path(str(config_path) + '.lock')
    private_directory(path.parent)
    fd = os.open(path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    try:
        private_file(path)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise BridgeError('Another bridge runner is using this configuration') from None
        yield
    finally:
        os.close(fd)


class Journal:
    def __init__(self, path):
        path = Path(path)
        private_directory(path.parent)
        fd = os.open(path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
        os.close(fd)
        private_file(path)
        self.db = sqlite3.connect(path, check_same_thread=False)
        self.lock = threading.Lock()
        self.db.execute('PRAGMA journal_mode=DELETE')
        self.db.execute('PRAGMA synchronous=FULL')
        self.db.execute('CREATE TABLE IF NOT EXISTS jobs (id TEXT PRIMARY KEY, digest TEXT NOT NULL, state TEXT NOT NULL, reported INTEGER NOT NULL DEFAULT 0)')
        self.db.commit()

    def reserve(self, job):
        with self.lock:
            try:
                self.db.execute('INSERT INTO jobs(id,digest,state) VALUES(?,?,?)',
                                (job['id'], job.get('payload_sha256') or '', 'reserved'))
                self.db.commit()
            except sqlite3.IntegrityError:
                raise BridgeError('Job already recorded locally; never replayed') from None

    def state(self, job_id, state, reported=False):
        with self.lock:
            self.db.execute('UPDATE jobs SET state=?,reported=? WHERE id=?', (state, int(reported), job_id))
            self.db.commit()

    def pending(self):
        with self.lock:
            return list(self.db.execute('SELECT id,state FROM jobs WHERE reported=0'))

    def close(self):
        self.db.close()


class Runner:
    def __init__(self, api, driver, journal, bridge_id, selected=None, arm_seconds=0, clock=time.monotonic):
        self.api, self.driver, self.journal = api, driver, journal
        self.bridge_id, self.selected = bridge_id, selected
        self.clock = clock
        self.deadline = clock() + arm_seconds
        self.stop = threading.Event()
        self.abort = threading.Event()
        self.interacted = threading.Event()
        self.active = None
        self.future = None
        self.pool = ThreadPoolExecutor(max_workers=1, thread_name_prefix='cutter')

    def armed(self):
        return not self.stop.is_set() and self.selected is not None and self.clock() < self.deadline

    def event(self, job_id, status, message, result=None):
        reply = self.api.call('POST', '/api/bridge-agent/jobs/' + identifier(job_id) + '/events',
                              {'status': status, 'message': message, 'result': result})
        require(type(reply) is dict and reply.get('id') == job_id and reply.get('bridge_id') == self.bridge_id
                and reply.get('status') == status, 'Job event acknowledgement was not accepted')
        return reply

    def recover(self):
        for job_id, _ in self.journal.pending():
            # Reconcile a lost terminal ACK/server restart without mutating a terminal
            # remote outcome or reissuing any device operation.
            self.journal.state(job_id, 'uncertain')
            remote = self.api.call('GET', '/api/bridge-agent/jobs/' + identifier(job_id))
            require(type(remote) is dict and remote.get('id') == job_id and
                    remote.get('bridge_id') == self.bridge_id, 'Recovery job ownership mismatch')
            status = remote.get('status')
            if status in ('claimed', 'running'):
                self.event(job_id, 'uncertain', 'Local journal recovery; never retried. ' + STOP_GUIDANCE)
            else:
                require(status in ('completed', 'failed', 'uncertain', 'cancelled', 'expired'),
                        'Recovery refuses an undispatched remote job')
            self.journal.state(job_id, 'uncertain', reported=True)

    def validate(self, job):
        require(type(job) is dict and job.get('bridge_id') == self.bridge_id and job.get('status') == 'claimed',
                'Wrong bridge or unclaimed job')
        identifier(job.get('id'))
        kind = job.get('kind')
        if kind == 'cut':
            require(self.armed(), 'Cut is not armed in this bounded local session')
            return validate_cut(job, self.selected)
        if kind == 'probe':
            target = device(job.get('device'))
            require(same_device(target, self.selected), 'Probe differs from locally selected device')
        else:
            require(kind == 'scan' and job.get('transport') in ('ble', 'bluetooth'), 'Unknown job kind or transport')
        return None

    def work(self, job, payload):
        # Commit before the ACK and again before any SDK interaction, including BLE initialization.
        try:
            self.event(job['id'], 'running', 'Operator job starting; BLE connection can initialize/reset the session')
        except Exception:
            self.journal.state(job['id'], 'uncertain')
            return 'uncertain', 'Running ACK failed; no SDK interaction occurred; no retry', None
        try:
            require(not self.abort.is_set(), 'Runner stopped before device interaction')
            if job['kind'] == 'cut':
                require(self.armed(), 'Arming window expired before device interaction')
                # The network ACK may consume the last seconds of preparation validity.
                payload = validate_cut(job, self.selected)
            self.journal.state(job['id'], 'interacting')
            self.interacted.set()
            result = (self.driver.scan(job['transport']) if job['kind'] == 'scan'
                      else self.driver.execute(job['device'], payload, self.abort))
            require(not self.abort.is_set(), 'Network or operator interruption after SDK interaction')
            self.journal.state(job['id'], 'completed')
            return 'completed', 'Discovery finished' if job['kind'] == 'scan' else 'Device reports ready', result
        except BaseException:
            status = 'uncertain' if self.interacted.is_set() else 'failed'
            self.journal.state(job['id'], status)
            return status, 'Job interrupted; no replay. ' + STOP_GUIDANCE, None

    def dispatch(self, job):
        # Reserve even invalid jobs, so an attacker cannot turn validation failures into retries.
        self.journal.reserve(job)
        try:
            payload = self.validate(job)
        except (BridgeError, ValueError, TypeError, KeyError):
            self.journal.state(job['id'], 'failed')
            self.event(job['id'], 'failed', 'Independent local job validation rejected the plan')
            self.journal.state(job['id'], 'failed', reported=True)
            return
        self.active = job['id']
        self.interacted.clear()
        self.abort.clear()
        self.future = self.pool.submit(self.work, job, payload)

    def finish(self):
        status, message, result = self.future.result()
        if self.interacted.is_set() and self.abort.is_set():
            status, message, result = 'uncertain', 'Session interrupted after SDK interaction. ' + STOP_GUIDANCE, None
            self.journal.state(self.active, status)
        try:
            self.event(self.active, status, message, result)
            self.journal.state(self.active, status, reported=True)
        except Exception:
            self.journal.state(self.active, 'uncertain')
            self.abort.set()
            self.stop.set()
            raise BridgeError('Terminal ACK failed; local outcome uncertain; never retry the cut') from None
        finally:
            self.active, self.future = None, None

    def tick(self):
        if self.future is not None and self.future.done():
            self.finish()
        reply = self.api.call('POST', '/api/bridge-agent/poll',
                              {'armed': self.armed(), 'busy_job': self.active or '', 'device': self.selected})
        require(type(reply) is dict and reply.get('bridge_id') == self.bridge_id, 'Paired bridge identity mismatch')
        job = reply.get('job')
        if job is not None:
            require(self.active is None, 'Server dispatched a second job while a device job is active')
            self.dispatch(job)

    def run(self):
        error = None
        try:
            self.recover()
            while not self.stop.is_set():
                self.tick()
                self.stop.wait(2)
        except KeyboardInterrupt:
            self.stop.set()
            self.abort.set()
        except Exception as exc:
            self.stop.set()
            self.abort.set()
            error = exc
        finally:
            self.pool.shutdown(wait=True, cancel_futures=False)
            if self.future is not None:
                try:
                    self.finish()
                except Exception as exc:
                    error = error or exc
            # Do not poll on shutdown: that could claim a queued discovery job. Presence
            # (including the previous armed heartbeat) expires after the server's 15s window.
        if error:
            raise BridgeError('Bridge stopped after a transport, journal, or protocol error. ' + STOP_GUIDANCE) from None
