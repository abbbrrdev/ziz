import importlib.util
import json
import os
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('monitor', os.path.join(os.path.dirname(__file__), 'monitor.py'))
monitor = importlib.util.module_from_spec(spec)
spec.loader.exec_module(monitor)

class MonitorTest(unittest.TestCase):
    def test_details_and_unknown(self):
        details = {'telegram': {'enabled': True, 'last_success': '2026-01-01T00:00:00Z'}, 'whatsapp': {'enabled': True, 'connected': True, 'logged_out': False, 'last_event': '2026-01-01T00:00:00Z'}, 'backup': {'last_run': 'date', 'result': 'success'}, 'disk': {'used_percent': 85}}
        def fetch(url):
            return json.dumps(details).encode() if url == monitor.DETAILS else b'ok'
        with patch.object(monitor, 'EXTERNAL', 'url'), patch.object(monitor, 'fetch', side_effect=fetch), patch.object(monitor, 'unit', return_value={'ActiveState': 'active'}), patch.object(monitor.time, 'time', return_value=1767225600), patch.object(monitor, 'TELEGRAM_ENABLED', True), patch.object(monitor, 'WHATSAPP_ENABLED', True):
            self.assertTrue(all(monitor.checks().values()))
            details['telegram']['last_success'] = None
            details['whatsapp']['last_event'] = None
            details['disk']['used_percent'] = None
            details['backup']['result'] = ''
            result = monitor.checks()
            for key in ('session_telegram', 'session_whatsapp', 'disk', 'backup'):
                self.assertFalse(result[key])
            details['telegram']['enabled'] = False
            details['whatsapp']['enabled'] = False
            self.assertNotIn('session_telegram', monitor.checks())
            self.assertNotIn('session_whatsapp', monitor.checks())

    def test_stale_and_invalid_details(self):
        with patch.object(monitor, 'EXTERNAL', 'url'), patch.object(monitor, 'unit', return_value={'ActiveState': 'active'}), patch.object(monitor, 'fetch', return_value=b'{}'), patch.object(monitor, 'TELEGRAM_ENABLED', True), patch.object(monitor, 'WHATSAPP_ENABLED', True):
            result = monitor.checks()
            for key in ('session_telegram', 'session_whatsapp', 'disk', 'backup'):
                self.assertFalse(result[key])
        with patch.object(monitor, 'EXTERNAL', 'url'), patch.object(monitor, 'unit', return_value={'ActiveState': 'active'}), patch.object(monitor, 'fetch', return_value=json.dumps({'telegram': {'enabled': True, 'last_success': '2026-01-01T00:00:00Z'}}).encode()), patch.object(monitor.time, 'time', return_value=1767225901), patch.object(monitor, 'TELEGRAM_ENABLED', True):
            self.assertFalse(monitor.checks()['session_telegram'])

    def test_alert_repeat_recovery_and_unknown(self):
        with tempfile.TemporaryDirectory() as d, patch.object(monitor, 'STATE_DIR', d), patch.object(monitor, 'TOKEN', 'token'), patch.object(monitor, 'OPERATORS', ['123']), patch.object(monitor, 'EXTERNAL', 'url'), patch.object(monitor, 'DRY_RUN', False), patch.object(monitor, 'checks') as checks, patch.object(monitor, 'notify', return_value=True) as send, patch.object(monitor.time, 'time') as now:
            checks.return_value = {'session_whatsapp': False}
            now.return_value = 10000
            monitor.run()
            now.return_value += 1799
            monitor.run()
            self.assertEqual(send.call_count, 1)
            now.return_value += 1
            monitor.run()
            self.assertEqual(send.call_count, 2)
            checks.return_value = {'session_whatsapp': None}
            monitor.run()
            self.assertEqual(send.call_count, 2)
            checks.return_value = {'session_whatsapp': True}
            monitor.run()
            self.assertEqual(send.call_count, 3)
            self.assertIn('восстановлено', send.call_args.args[1])

    def test_flapping_keeps_alert_throttle(self):
        with tempfile.TemporaryDirectory() as d, patch.object(monitor, 'STATE_DIR', d), patch.object(monitor, 'TOKEN', 'token'), patch.object(monitor, 'OPERATORS', ['123']), patch.object(monitor, 'EXTERNAL', 'url'), patch.object(monitor, 'DRY_RUN', False), patch.object(monitor, 'checks') as checks, patch.object(monitor, 'notify', return_value=True) as send, patch.object(monitor.time, 'time') as now:
            now.return_value = 10000
            checks.return_value = {'service': False}
            monitor.run()
            now.return_value += 10
            checks.return_value = {'service': True}
            monitor.run()
            self.assertEqual(send.call_count, 2)
            now.return_value += 10
            checks.return_value = {'service': False}
            monitor.run()
            self.assertEqual(send.call_count, 2)
            now.return_value = 11799
            monitor.run()
            self.assertEqual(send.call_count, 2)
            now.return_value = 11800
            monitor.run()
            self.assertEqual(send.call_count, 3)
            self.assertIn('сбой', send.call_args.args[1])

    def test_dry_run_never_sends_or_writes(self):
        with tempfile.TemporaryDirectory() as d, patch.object(monitor, 'STATE_DIR', d), patch.object(monitor, 'DRY_RUN', True), patch.object(monitor, 'checks', return_value={'service': False}), patch.object(monitor, 'notify') as send:
            self.assertEqual(monitor.run(), 0)
            send.assert_not_called()
            self.assertEqual(os.listdir(d), [])

    def test_failed_delivery_retries(self):
        with tempfile.TemporaryDirectory() as d, patch.object(monitor, 'STATE_DIR', d), patch.object(monitor, 'TOKEN', 'token'), patch.object(monitor, 'OPERATORS', ['123']), patch.object(monitor, 'EXTERNAL', 'url'), patch.object(monitor, 'DRY_RUN', False), patch.object(monitor, 'checks', return_value={'service': False}), patch.object(monitor, 'notify', side_effect=[False, True]) as send:
            monitor.run()
            monitor.run()
            self.assertEqual(send.call_count, 2)

if __name__ == '__main__':
    unittest.main()
