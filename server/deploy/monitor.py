#!/usr/bin/env python3
"""Independent, bounded Ziz health checks; configuration via systemd environment."""
import datetime
import fcntl
import json
import os
import re
import subprocess
import sys
import tempfile
import time
import urllib.parse
import urllib.request

STATE_DIR = os.environ.get('ZIZ_MONITOR_STATE_DIR', '/var/lib/ziz-monitor')
LOCAL = os.environ.get('ZIZ_MONITOR_LOCAL_URL', 'http://127.0.0.1:8790/healthz')
HEALTH_ADDR = os.environ.get('ZIZ_HEALTH_ADDR') or '127.0.0.1:8792'
DETAILS = f'http://{HEALTH_ADDR}/healthz/details'
TELEGRAM_ENABLED = os.environ.get('ZIZ_MONITOR_TELEGRAM', 'on') == 'on'
WHATSAPP_ENABLED = os.environ.get('ZIZ_MONITOR_WHATSAPP', 'on') == 'on'
TELEGRAM_MAX_AGE = os.environ.get('ZIZ_MONITOR_TELEGRAM_MAX_AGE_SECONDS', '300')
DRY_RUN = os.environ.get('ZIZ_MONITOR_DRY_RUN', 'off') == 'on'
EXTERNAL = os.environ.get('ZIZ_MONITOR_EXTERNAL_URL', '')
TOKEN = os.environ.get('TELEGRAM_BOT_TOKEN', '')
OPERATORS = [m.group(1) for x in os.environ.get('ZIZ_OPERATORS', '').split(',') if (m := re.fullmatch(r'\s*tg:(-?\d+)(?:\s*=.*)?\s*', x))]


def fetch(url):
    with urllib.request.urlopen(url, timeout=10) as response:
        if response.status != 200:
            raise ValueError('HTTP status')
        return response.read(65537)


def unit(name):
    result = subprocess.run(['systemctl', 'show', name, '--property=ActiveState,Result,LoadState,ExecMainExitTimestamp'], capture_output=True, text=True, timeout=10, check=True)
    return dict(line.split('=', 1) for line in result.stdout.splitlines() if '=' in line)


def checks():
    result = {}
    try:
        result['service'] = unit('ziz.service').get('ActiveState') == 'active'
    except (OSError, subprocess.SubprocessError):
        result['service'] = False
    for key, url in [('local', LOCAL), ('external', EXTERNAL)]:
        try:
            if not url:
                raise ValueError('missing URL')
            result[key] = len(fetch(url)) <= 65536
        except (OSError, ValueError):
            result[key] = False

    # Missing or malformed details are failures, never evidence of recovery.
    result.update(disk=False, backup=False)
    if TELEGRAM_ENABLED:
        result['session_telegram'] = False
    if WHATSAPP_ENABLED:
        result['session_whatsapp'] = False
    try:
        body = fetch(DETAILS)
        if len(body) > 65536:
            raise ValueError('response too large')
        details = json.loads(body)
        disk = details.get('disk', {}).get('used_percent')
        if type(disk) in (int, float) and 0 <= disk <= 100:
            result['disk'] = disk <= 85
        backup = details.get('backup', {})
        result['backup'] = isinstance(backup.get('last_run'), str) and bool(backup['last_run'].strip()) and backup.get('result') == 'success'
        if TELEGRAM_ENABLED and details.get('telegram', {}).get('enabled') is False:
            result.pop('session_telegram')
        elif TELEGRAM_ENABLED:
            try:
                if details.get('telegram', {}).get('enabled') is not True:
                    raise ValueError('unknown channel state')
                stamp = details.get('telegram', {}).get('last_success')
                if not isinstance(stamp, str):
                    raise ValueError('missing timestamp')
                timestamp = datetime.datetime.fromisoformat(stamp.replace('Z', '+00:00'))
                if timestamp.tzinfo is None:
                    raise ValueError('missing timezone')
                age = time.time() - timestamp.timestamp()
                max_age = int(TELEGRAM_MAX_AGE)
                result['session_telegram'] = max_age > 0 and 0 <= age <= max_age
            except (ValueError, TypeError, OverflowError):
                pass
        if WHATSAPP_ENABLED and details.get('whatsapp', {}).get('enabled') is False:
            result.pop('session_whatsapp')
        elif WHATSAPP_ENABLED:
            wa = details.get('whatsapp', {})
            event = wa.get('last_event')
            try:
                stamp = datetime.datetime.fromisoformat(event.replace('Z', '+00:00')) if isinstance(event, str) else None
                valid_event = stamp is not None and stamp.tzinfo is not None
            except (ValueError, OverflowError):
                valid_event = False
            result['session_whatsapp'] = wa.get('enabled') is True and wa.get('connected') is True and wa.get('logged_out') is False and valid_event
    except (OSError, ValueError, TypeError, AttributeError):
        pass
    return result


def notify(chat, message):
    data = urllib.parse.urlencode({'chat_id': chat, 'text': message}).encode()
    req = urllib.request.Request('https://api.telegram.org/bot' + TOKEN + '/sendMessage', data=data)
    try:
        reply = json.loads(fetch_request(req))
        return reply.get('ok') is True
    except (OSError, ValueError):
        return False


def fetch_request(request):
    with urllib.request.urlopen(request, timeout=10) as response:
        return response.read(65537)


def run():
    if not DRY_RUN and (not EXTERNAL or not TOKEN or not OPERATORS):
        print('monitor: set TELEGRAM_BOT_TOKEN, ZIZ_OPERATORS and ZIZ_MONITOR_EXTERNAL_URL', file=sys.stderr)
        return 1
    if DRY_RUN:
        print(json.dumps(checks(), ensure_ascii=False, sort_keys=True))
        return 0
    os.makedirs(STATE_DIR, mode=0o700, exist_ok=True)
    with open(os.path.join(STATE_DIR, 'lock'), 'a') as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return 0
        path = os.path.join(STATE_DIR, 'state.json')
        try:
            with open(path) as f:
                state = json.load(f)
        except FileNotFoundError:
            state = {}
        now = time.time()
        labels = {'service': 'Сервис Ziz', 'local': 'Внутренняя проверка', 'external': 'Внешняя проверка', 'disk': 'Диск заполнен более чем на 85% или недоступен', 'backup': 'Резервное копирование', 'session_telegram': 'Сессия Telegram', 'session_whatsapp': 'Сессия WhatsApp'}
        statuses = checks()
        for key in labels:
            good = statuses.get(key)
            if good is None:
                continue
            entry = state.setdefault(key, {})
            for chat in OPERATORS:
                previous = entry.setdefault(chat, {'alerted': False, 'last': 0})
                if not good and (not previous['last'] or now - previous['last'] >= 1800):
                    if notify(chat, '⚠️ Ziz: ' + labels[key] + ' — сбой.'):
                        previous.update(alerted=True, last=now)
                elif good and previous['alerted']:
                    if notify(chat, '✅ Ziz: ' + labels[key] + ' — восстановлено.'):
                        previous.update(alerted=False)
        fd, temp = tempfile.mkstemp(dir=STATE_DIR, prefix='.state-')
        try:
            with os.fdopen(fd, 'w') as f:
                json.dump(state, f)
            os.replace(temp, path)
        finally:
            if os.path.exists(temp):
                os.unlink(temp)
    return 0


if __name__ == '__main__':
    sys.exit(run())
