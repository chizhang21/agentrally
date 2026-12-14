"""Local-process fixtures; never inherit deployment settings or cluster targets."""
from contextlib import contextmanager, ExitStack
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
from urllib.request import urlopen

ROOT = Path(__file__).resolve().parents[2]


def environment():
    return {key: value for key, value in os.environ.items()
            if not key.startswith('AGENTRALLY_') and key not in ('KUBECONFIG', 'GIN_MODE')}


def free_port():
    with socket.socket() as listener:
        listener.bind(('127.0.0.1', 0))
        return listener.getsockname()[1]


def stop(process):
    if process.poll() is not None:
        return
    process.terminate()
    try:
        process.wait(timeout=10)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait(timeout=10)


def start(stack, binary, env, origin, log_path=None):
    log = open(log_path, 'w') if log_path else subprocess.DEVNULL
    if log_path:
        stack.callback(log.close)
    process = subprocess.Popen([str(binary)], env=env, stdout=log, stderr=subprocess.STDOUT)
    stack.callback(stop, process)
    for _ in range(100):
        assert process.poll() is None, 'platform component exited before readiness'
        try:
            with urlopen(origin + '/healthz', timeout=1):
                return process
        except OSError:
            time.sleep(.1)
    raise AssertionError('platform component did not start')


def backend_environment(directory, backend, console):
    return {**environment(), 'GIN_MODE': 'release', 'AGENTRALLY_API_ADDR': backend.removeprefix('http://'),
            'AGENTRALLY_STORAGE_TYPE': 'sqlite', 'AGENTRALLY_SQLITE_PATH': str(Path(directory) / 'metadata.db'),
            'AGENTRALLY_AUTH_PUBLIC_URL': console, 'AGENTRALLY_AUTH_API_PUBLIC_URL': backend,
            'AGENTRALLY_AUTH_COOKIE_SECURE': 'false', 'AGENTRALLY_CLUSTERS_FILE': '',
            'AGENTRALLY_BOOTSTRAP_ADMIN_USERNAME': 'admin',
            'AGENTRALLY_BOOTSTRAP_ADMIN_PASSWORD': 'platform-e2e-test-password',
            'AGENTRALLY_BOOTSTRAP_ADMIN_REQUIRE_PASSWORD_CHANGE': 'false'}


@contextmanager
def console_server(binary=None):
    """Serve embedded assets and actual page routing; fixture only the public API."""
    with tempfile.TemporaryDirectory(prefix='agentrally-console-browser-') as directory, ExitStack() as stack:
        if not binary:
            binary = Path(directory) / 'ui'
            subprocess.run(['go', 'build', '-o', str(binary), './ui/cmd/ui'], cwd=ROOT, check=True)
        origin = f'http://127.0.0.1:{free_port()}'
        start(stack, binary, {**environment(), 'AGENTRALLY_UI_ADDR': origin.removeprefix('http://'),
                             'AGENTRALLY_ORCHESTRATOR_URL': 'http://127.0.0.1:9'}, origin)
        yield origin
