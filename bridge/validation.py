"""Independent validation of immutable, server-generated A4 cut plans."""
import hashlib
import json
import math
import re
import uuid
from datetime import datetime, timezone


class BridgeError(Exception):
    pass


def require(condition, message):
    if not condition:
        raise BridgeError(message)


def exact_keys(value, keys, label):
    require(type(value) is dict and set(value) == set(keys), label + ': unexpected schema')


def integer(value, low, high, label):
    require(type(value) is int and low <= value <= high, label + ': out of range')


def identifier(value):
    require(type(value) is str, 'Invalid job identifier')
    try:
        require(str(uuid.UUID(value)) == value.lower(), 'Invalid job identifier')
    except (ValueError, AttributeError):
        raise BridgeError('Invalid job identifier') from None
    return value


def device(value):
    exact_keys(value, ('id', 'name', 'transport'), 'Device')
    for key in ('id', 'name'):
        require(type(value[key]) is str and len(value[key]) <= 256, 'Invalid device ' + key)
        require(not any(ord(c) < 32 or ord(c) == 127 for c in value[key]), 'Invalid device text')
    require(bool(value['id']), 'Select an exact host-local device identifier')
    require(value['transport'] in ('ble', 'bluetooth'), 'Unsupported device transport')
    if value['transport'] == 'bluetooth':
        require(re.fullmatch(r'(?:[0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}', value['id']) is not None,
                'RFCOMM requires an explicitly paired Bluetooth MAC address')
    return value


def same_device(a, b):
    return a is not None and b is not None and a['id'] == b['id'] and a['transport'] == b['transport']


def strict_json(raw):
    def pairs(items):
        result = {}
        for key, value in items:
            require(key not in result, 'Duplicate JSON property')
            result[key] = value
        return result
    def invalid_constant(value):
        raise BridgeError('Non-finite JSON number')
    try:
        return json.loads(raw, object_pairs_hook=pairs, parse_constant=invalid_constant)
    except (ValueError, TypeError, RecursionError):
        raise BridgeError('Invalid payload JSON') from None


def validate_cut(job, selected, now=None):
    require(job.get('kind') == 'cut', 'Expected a cut job')
    raw = job.get('payload_json')
    require(type(raw) is str and 0 < len(raw.encode('utf-8')) <= 1024 * 1024, 'Missing or oversized exact payload JSON')
    digest = job.get('payload_sha256')
    require(type(digest) is str and re.fullmatch('[0-9a-f]{64}', digest) is not None, 'Invalid payload digest')
    require(hashlib.sha256(raw.encode('utf-8')).hexdigest() == digest, 'Exact payload SHA256 mismatch')
    payload = strict_json(raw)
    # Compare JSON types too: Python otherwise equates true with 1.
    require(json.dumps(payload, sort_keys=True, separators=(',', ':')) ==
            json.dumps(job.get('payload'), sort_keys=True, separators=(',', ':'), allow_nan=False),
            'Raw and parsed payload disagree')
    exact_keys(payload, ('schema_version', 'project_id', 'revision', 'cut_sheet', 'page_width_mm',
                        'page_height_mm', 'registration', 'device', 'settings', 'paths'), 'Cut payload')
    integer(payload['schema_version'], 1, 1, 'Schema version')
    require(type(payload['project_id']) is str and 0 < len(payload['project_id']) <= 256, 'Invalid project ID')
    integer(payload['revision'], 1, 2**63 - 1, 'Revision')
    integer(payload['cut_sheet'], 1, 2**31 - 1, 'Cut sheet')
    for key, expected in (('page_width_mm', 210), ('page_height_mm', 297)):
        require(type(payload[key]) in (int, float) and payload[key] == expected, 'Only A4 is supported')
    require(payload['registration'] is False, 'Registration is forbidden')
    device(payload['device'])
    device(job.get('device'))
    require(same_device(payload['device'], job['device']) and same_device(payload['device'], selected),
            'Cut plan does not match the locally selected physical device')
    settings = payload['settings']
    exact_keys(settings, ('speed', 'force', 'depth', 'passes', 'tool', 'mat'), 'Cut settings')
    for key, low, high in (('speed', 1, 10), ('force', 1, 33), ('depth', 0, 10), ('passes', 1, 10)):
        integer(settings[key], low, high, key)
    require(settings['tool'] in ('autoblade', 'pen') and settings['mat'] == 'cameo_12x12', 'Unsupported tool or mat')
    require(settings['tool'] != 'pen' or settings['depth'] == 0, 'Pen requires depth zero')
    paths = payload['paths']
    require(type(paths) is list and 1 <= len(paths) <= 9, 'Invalid path count')
    total = 0
    for path in paths:
        require(type(path) is list and 4 <= len(path) <= 1024, 'Invalid closed curve point count')
        total += len(path)
        for point in path:
            require(type(point) is list and len(point) == 2, 'Invalid XY point')
            for coordinate, maximum in zip(point, (210, 297)):
                require(type(coordinate) in (int, float) and math.isfinite(coordinate) and 0 <= coordinate <= maximum,
                        'Non-finite or out-of-page coordinate')
        require(path[0] == path[-1], 'Open cut curve rejected')
        require(len({tuple(p) for p in path[:-1]}) >= 3, 'Degenerate cut curve')
    require(total <= 8192, 'Too many cut points')
    try:
        expiry = datetime.fromisoformat(job['expires_at'].replace('Z', '+00:00'))
        require(expiry.tzinfo is not None and expiry > (now or datetime.now(timezone.utc)), 'Cut plan expired')
    except (KeyError, ValueError, TypeError):
        raise BridgeError('Invalid cut expiry') from None
    return payload
