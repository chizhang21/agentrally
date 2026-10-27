#!/usr/bin/env python3
"""Resolve the reviewed Operator pin for CI checkout outputs."""
import json
from pathlib import Path
import re

pin = json.loads((Path(__file__).resolve().parents[1] / 'tests/operator.lock.json').read_text())
if not re.fullmatch(r'[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+', pin['repository']):
    raise SystemExit('Operator repository must be owner/name')
if not re.fullmatch(r'[0-9a-f]{40}', pin['revision']):
    raise SystemExit('Operator revision must be an exact commit SHA')
print('repository=' + pin['repository'])
print('revision=' + pin['revision'])
