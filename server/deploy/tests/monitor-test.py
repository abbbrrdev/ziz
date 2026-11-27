#!/usr/bin/env python3
"""Check monitor address configuration in isolated imports."""
import importlib.util
import os
from pathlib import Path
from unittest.mock import patch

SCRIPT = Path(__file__).resolve().parent.parent / 'monitor.py'


def load(env):
    with patch.dict(os.environ, env, clear=True):
        spec = importlib.util.spec_from_file_location('monitor', SCRIPT)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        return module


assert load({}).DETAILS == 'http://127.0.0.1:8792/healthz/details'
assert load({'ZIZ_HEALTH_ADDR': '127.0.0.1:9876'}).DETAILS == 'http://127.0.0.1:9876/healthz/details'
assert load({'ZIZ_HEALTH_ADDR': '[::1]:9876'}).DETAILS == 'http://[::1]:9876/healthz/details'
assert load({'ZIZ_HEALTH_ADDR': '127.0.0.1:9876', 'ZIZ_MONITOR_DETAILS_URL': 'http://localhost/custom'}).DETAILS == 'http://127.0.0.1:9876/healthz/details'
print('monitor address tests passed')
