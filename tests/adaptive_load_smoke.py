"""Load the gradual-drain plugin into an isolated current CPA binary, with no credentials.
Usage: python3 tests/adaptive_load_smoke.py <cpa-binary> <plugin-dylib>
"""
import json
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path


def main():
    binary, library = map(lambda x: Path(x).resolve(), sys.argv[1:3])
    old_library = Path(sys.argv[3]).resolve() if len(sys.argv)>3 else None
    with tempfile.TemporaryDirectory(prefix='qrr-adaptive-') as temp:
        root = Path(temp)
        (root/'auth').mkdir()
        plugins = root/'plugins/darwin/arm64'
        plugins.mkdir(parents=True)
        shutil.copy2(old_library or library, plugins/('kpatdev-quota-router-v1.1.0-minillm.6.dylib' if old_library else 'kpatdev-quota-router-v1.1.0-minillm.10.dylib'))
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', 0))
            port = sock.getsockname()[1]
        config = root/'config.yaml'
        config.write_text(f'''config-version: 8
server:
  host: 127.0.0.1
  port: {port}
management:
  secret-key: adaptive-test-key
  disable-control-panel: true
access:
  api-keys: [adaptive-test-client]
oauth:
  auth-dir: {root/'auth'}
plugins:
  enabled: true
  dir: {root/'plugins'}
  configs:
    kpatdev-quota-router:
      enabled: true
      mode: active
      strategy: {"reset_first" if old_library else "adaptive_drain"}
      state_dir: {root/'state'}
''')
        log = (root/'server.log').open('w')
        proc = subprocess.Popen([str(binary), '--config', str(config), '--local-model'], cwd=root, stdout=log, stderr=subprocess.STDOUT)
        def get(path):
            req = urllib.request.Request(f'http://127.0.0.1:{port}'+path, headers={'Authorization':'Bearer adaptive-test-key'})
            with urllib.request.urlopen(req, timeout=5) as response:
                return json.load(response)
        try:
            deadline = time.monotonic()+40
            while True:
                try:
                    settings = get('/v0/management/plugins/kpatdev-quota-router/settings')
                    break
                except (OSError, ValueError):
                    if proc.poll() is not None or time.monotonic()>deadline:
                        raise AssertionError((root/'server.log').read_text()[-5000:])
                    time.sleep(.25)
            if old_library:
                shutil.copy2(library, plugins/'kpatdev-quota-router-v1.1.0-minillm.10.dylib')
                patch={'strategy':'adaptive_drain','store':{'version':'1.1.0-minillm.10'}}
                req=urllib.request.Request(f'http://127.0.0.1:{port}/v8/management/config/plugins/configs/kpatdev-quota-router',data=json.dumps(patch).encode(),method='PATCH',headers={'Authorization':'Bearer adaptive-test-key','Content-Type':'application/json'})
                with urllib.request.urlopen(req,timeout=10) as response: response.read()
                deadline=time.monotonic()+30
                while True:
                    settings=get('/v0/management/plugins/kpatdev-quota-router/settings')
                    if settings['config']['strategy']=='adaptive_drain' and 'drain_team_headroom' in settings['config']: break
                    if time.monotonic()>deadline: raise AssertionError('hot reload did not complete')
                    time.sleep(.25)
                assert proc.poll() is None
                print('PASS: old plugin hot-swapped to new library in the same proxy process')
            c=settings['config']
            assert c['strategy']=='adaptive_drain', c
            assert c['drain_min_headroom']==20 and c['drain_team_headroom']==35
            assert c['drain_lookback']=='6h0m0s' and c['drain_max_weight']==3
            fields={f['name']:f for f in settings['schema']}
            assert 'adaptive_drain' in fields['strategy']['enum']
            assert fields['drain_team_headroom']['group']=='Drain'
            listing=get('/v8/management/plugins')
            p=next(p for p in listing['plugins'] if p['id']=='kpatdev-quota-router')
            assert p['registered'] and p['metadata']['version']=='1.1.0-minillm.10'
            overview=get('/v0/management/plugins/kpatdev-quota-router/overview')
            assert overview['plugin']['state_writable'], overview['plugin']
            status=get('/v0/management/plugins/kpatdev-quota-router/status')
            assert not status.get('worker_failed')
            print('PASS: current CPA loaded plugin; active adaptive strategy, schema, 20/35% floors, 6h lookback, 3x cap verified; no upstream credentials used')
        finally:
            proc.terminate()
            try: proc.wait(timeout=15)
            except subprocess.TimeoutExpired: proc.kill(); proc.wait()
            log.close()

if __name__=='__main__':
    main()
