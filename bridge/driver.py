"""Small adapter around the external GPLv2 inkscape-silhouette SDK; no USB fallback."""
import importlib
import importlib.util
import os
from pathlib import Path
import re
import subprocess
import sys

from validation import BridgeError, device, require

DRIVER_REVISION = 'bd63aa85efcfdb37e4a62aeb8c2a3b007bcd3025'
MODEL = re.compile(r'^CAMEO\s+5(?:\s+(?:ALPHA(?:\s+PLUS)?|PLUS))?\s+V\d+(?:\.\d+)+(?:\s*)$', re.I)


def load_sdk(path=None):
    path = path or os.environ.get('LBS_SILHOUETTE_DRIVER_PATH')
    if not path:
        try:
            specification = importlib.util.find_spec('silhouette')
        except (ImportError, ValueError):
            specification = None
        require(specification is not None and specification.submodule_search_locations,
                'Pinned SDK is absent; install the Nix package or use --driver-path')
        path = Path(next(iter(specification.submodule_search_locations))).parent
    if path:
        root = Path(path).expanduser().resolve()
        marker = root / 'DRIVER_REVISION'
        if marker.is_file():
            revision = marker.read_text().strip()
        else:
            try:
                revision = subprocess.run(['git', '-C', str(root), 'rev-parse', 'HEAD'],
                                          check=True, capture_output=True, text=True).stdout.strip()
                dirty = subprocess.run(['git', '-C', str(root), 'status', '--porcelain', '--untracked-files=no'],
                                       check=True, capture_output=True, text=True).stdout
                require(not dirty, 'Driver checkout has modified tracked files')
            except (OSError, subprocess.SubprocessError):
                raise BridgeError('Driver path needs a pinned git checkout or DRIVER_REVISION marker') from None
        require(revision == DRIVER_REVISION, 'Driver revision does not match the required pin')
        require((root / 'silhouette' / 'Graphtec.py').is_file(), 'Driver path must contain silhouette/Graphtec.py')
        sys.path.insert(0, str(root))
    try:
        sdk = importlib.import_module('silhouette.Graphtec')
    except (ImportError, SystemExit):
        raise BridgeError('Pinned driver, bleak, pyusb and libusb1 must be installed; use --driver-path') from None
    if path:
        require(Path(sdk.__file__).resolve().is_relative_to(root), 'A different driver was already imported')
    # The upstream BLE backpressure loop must never replay a possibly accepted write.
    sdk.BLETransport.WRITE_BACKPRESSURE_RETRIES = 0
    return sdk


class StrictTransport:
    """Turn timeout, zero/partial writes into hard errors before SDK retry logic."""
    def __init__(self, transport, abort):
        self.transport, self.abort = transport, abort

    def __getattr__(self, name):
        return getattr(self.transport, name)

    def write_bytes(self, data, timeout):
        require(not self.abort.is_set(), 'Session stopped; buffered motion may still continue')
        try:
            written = self.transport.write_bytes(data, timeout)
        except Exception:
            # Graphtec retries errno.ETIMEDOUT; do not expose that errno again.
            self.abort.set()
            raise BridgeError('Device write failed; outcome uncertain; no retry') from None
        if written != len(data):
            self.abort.set()
            raise BridgeError('Incomplete device write; outcome uncertain; no retry')
        return written


class Driver:
    def __init__(self, sdk):
        self.sdk = sdk

    def scan(self, transport):
        require(transport in ('ble', 'bluetooth'), 'Unknown scan transport')
        adapter = self.sdk.BLETransport if transport == 'ble' else self.sdk.BluetoothTransport
        found = adapter.discover(timeout=8, name_filter=lambda name: 'CAMEO' in (name or '').upper())
        result = []
        for identifier, name in found[:64]:
            result.append(device({'id': identifier, 'name': name or '', 'transport': transport}))
        return {'devices': result}

    def execute(self, selected, payload, abort):
        device(selected)
        base = self.sdk.SilhouetteCameo

        class StrictCameo(base):
            def write(self, data, is_query=False, timeout=10000):
                require(not abort.is_set(), 'Session is poisoned or stopped; refusing another SDK command')
                if self.transport is not None and not isinstance(self.transport, StrictTransport):
                    self.transport = StrictTransport(self.transport, abort)
                require(self.transport is not None, 'No connected device; refusing SDK dummy mode')
                return super().write(data, is_query=is_query, timeout=timeout)
            def read(self, size=64, timeout=5000):
                try:
                    return super().read(size=size, timeout=timeout)
                except Exception:
                    # The SDK's 10ms pre-write drain is allowed to find an empty buffer.
                    # Actual unanswered queries poison this session, including constructor
                    # firmware errors which upstream otherwise swallows and queries again.
                    if timeout > 10:
                        abort.set()
                    raise

            def wait_for_ready(self, timeout=30, poll_interval=2.0, verbose=False):
                state = super().wait_for_ready(timeout=timeout, poll_interval=poll_interval, verbose=verbose)
                require(state == 'ready', 'Device did not report ready; outcome uncertain')
                return state

        options = ({'bluetooth_le': True, 'bluetooth_identifier': selected['id']}
                   if selected['transport'] == 'ble' else {'bluetooth_addr': selected['id']})
        cutter = None
        with open(os.devnull, 'w') as log:
            try:
                # Construction can perform BLE initialization/reset and firmware queries.
                cutter = StrictCameo(log=log, dry_run=False, **options)
                actual = (getattr(cutter.transport, 'identifier', None) if selected['transport'] == 'ble'
                          else getattr(cutter.transport, 'address', None))
                require(type(actual) is str and actual.casefold() == selected['id'].casefold(),
                        'Connected physical device differs from selected identifier')
                firmware = cutter.get_version()
                require(type(firmware) is str and len(firmware) <= 128 and MODEL.fullmatch(firmware.strip()) is not None,
                        'Unsupported or unverified Cameo 5 firmware family')

                model = cutter.hardware.get('name', '')
                require(model in ('Silhouette_Cameo5', 'Silhouette_Cameo5_Plus',
                                  'Silhouette_Cameo5_Alpha', 'Silhouette_Cameo5_Alpha_Plus'),
                        'SDK did not identify a supported Cameo 5')
                require(cutter.status() == 'ready', 'Device must report ready; load the mat manually')
                if payload is not None:
                    settings = payload['settings']
                    if settings['tool'] == 'autoblade':
                        installed = cutter.get_tool_setup()
                        require(type(installed) is str and installed.split(',')[0] ==
                                str(self.sdk.SILHOUETTE_CAMEO4_TOOL_AUTOBLADE),
                                'Holder 1 must positively identify an installed AutoBlade')
                    cutter.setup(media=300, speed=settings['speed'], pressure=settings['force'],
                                 toolholder=1, pen=settings['tool'] == 'pen', cuttingmat='cameo_12x12',
                                 autoblade=settings['tool'] == 'autoblade', depth=settings['depth'],
                                 sharpencorners=False, trackenhancing=False, landscape=False,
                                 leftaligned=True, mediawidth=210.0, mediaheight=297.0)
                    cutter.wait_for_ready(timeout=120, poll_interval=0.5)
                    # Repeat the complete immutable path set without changing the origin or ejecting.
                    for _ in range(settings['passes']):
                        require(not abort.is_set(), 'Session stopped before next pass')
                        cutter.plot(mediawidth=210.0, mediaheight=297.0, margintop=0, marginleft=0,
                                    pathlist=payload['paths'], offset=(0, 0), bboxonly=False,
                                    regmark=False, regsearch=False, skip_init=True, skip_reset=True)
                        cutter.wait_for_ready(timeout=900, poll_interval=0.5)
                cutter.wait_for_ready(timeout=30, poll_interval=0.5)
                require(cutter.status() == 'ready', 'Final device status is not ready')
                return {'model': model, 'firmware': firmware.strip(), 'status': 'ready'}
            finally:
                if cutter is not None and cutter.transport is not None:
                    transport, cutter.transport = cutter.transport, None
                    transport.close()
