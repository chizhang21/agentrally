"""Real platform/UI processes and pinned agentgateway; local Connector fixture.

The fixture supplies restricted Operator identity projections. The separate Kind
suite exercises the real Operator and Kubernetes API.
Tool discovery, authorization, upstream calls and config reload use agentgateway.
"""
import argparse
import base64
from contextlib import ExitStack
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import secrets
import subprocess
import tempfile
import threading
import time
from urllib.error import HTTPError
from urllib.request import Request, urlopen

from processes import backend_environment, environment, free_port, start, stop


def request(url, method='GET', value=None, token=None, headers=None, timeout=14):
    extra = {'Content-Type': 'application/json', **(headers or {})}
    if token:
        extra['Authorization'] = 'Bearer ' + token
    req = Request(url, None if value is None else json.dumps(value).encode(), extra, method=method)
    try:
        response = urlopen(req, timeout=timeout)
    except HTTPError as error:
        response = error
    with response:
        raw = response.read().decode()
        if 'text/event-stream' in response.headers.get('Content-Type', ''):
            raw = '\n'.join(line[6:] for line in raw.splitlines() if line.startswith('data: '))
        try:
            result = json.loads(raw) if raw else None
        except json.JSONDecodeError:
            result = raw
        return response.status, result


def eventually(fn, expected, timeout=15):
    until = time.monotonic() + timeout
    actual = None
    while time.monotonic() < until:
        try:
            actual = fn()
        except OSError:
            time.sleep(.2)
            continue
        if expected(actual):
            return actual
        time.sleep(.2)
    raise AssertionError(f'Expected condition did not become true: {actual}')


class JSONHandler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def send(self, value, status=200):
        data = json.dumps(value).encode()
        self.send_response(status)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(data)))
        self.end_headers()
        try:
            self.wfile.write(data)
        except (BrokenPipeError, ConnectionResetError, ssl.SSLEOFError):
            pass


class OperatorFixture:
    uids = {'demo': 'demo-group-uid', 'other': 'other-group-uid'}
    namespace_uid = 'demo-namespace-uid'
    west_available = threading.Event()
    west_available.set()

    @classmethod
    def group(cls, name):
        return {'apiVersion': 'arally.io/v1alpha1', 'kind': 'AgentGroup',
                'metadata': {'name': name, 'uid': cls.uids[name], 'resourceVersion': '1', 'generation': 1},
                'spec': {}, 'status': {'namespace': 'agentrally-' + name, 'conditions': [
                    {'type': 'Ready', 'status': 'True', 'observedGeneration': 1}]}}

    @classmethod
    def execute(cls, cluster, operation):
        if cluster == 'west' and not cls.west_available.is_set():
            cls.west_available.wait(12)
            if not cls.west_available.is_set():
                return 503, {'apiVersion': 'v1', 'kind': 'Status', 'status': 'Failure',
                             'reason': 'ServiceUnavailable', 'code': 503}
        resource, name = operation['resource'], operation.get('name', '')
        scope = operation.get('scope')
        if operation['method'] != 'GET':
            return 501, {'apiVersion': 'v1', 'kind': 'Status', 'status': 'Failure', 'reason': 'NotImplemented', 'code': 501}
        if resource == 'agentgroups' and not name:
            return 200, {'apiVersion': 'meta.k8s.io/v1', 'kind': 'PartialObjectMetadataList',
                         'items': [{'apiVersion': 'meta.k8s.io/v1', 'kind': 'PartialObjectMetadata',
                                    'metadata': item['metadata']} for item in (cls.group(n) for n in cls.uids)]}
        if resource == 'agentgroups' and name in cls.uids and scope == {'groupName': name, 'groupUID': cls.uids[name]}:
            return 200, cls.group(name)
        if resource == 'namespaces' and name.startswith('agentrally-'):
            group_name = name.removeprefix('agentrally-')
            if group_name in cls.uids and scope == {'groupName': group_name, 'groupUID': cls.uids[group_name]}:
                uid = cls.namespace_uid if group_name == 'demo' else 'other-namespace-uid'
                return 200, {'metadata': {'name': name, 'uid': uid, 'resourceVersion': '1'},
                             'group': {**scope, 'namespaceUID': uid}}
        return 404, {'apiVersion': 'v1', 'kind': 'Status', 'status': 'Failure', 'reason': 'NotFound', 'code': 404}


def connector_worker(backend, cluster, token, stopped):
    base = backend + '/internal/connectors/' + cluster
    while not stopped.is_set():
        try:
            status, operation = request(base + '/requests', token=token, timeout=35)
            if status == 204:
                continue
            if status != 200:
                time.sleep(.2)
                continue
            code, body = OperatorFixture.execute(cluster, operation)
            response = {'id': operation['id'], 'status': code, 'body': body}
            request(base + '/responses', 'POST', response, token=token)
        except (OSError, ValueError):
            time.sleep(.2)


class MCP(JSONHandler):
    calls = []
    auth = []
    keys = []
    hosts = []

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get('Content-Length', 0))))
        self.auth.append((self.server.server_port, self.headers.get('Authorization'), self.headers.get('Cookie')))
        self.keys.append((self.server.server_port, self.headers.get('X-API-Key')))
        self.hosts.append((self.server.server_port, self.headers.get('Host')))
        if self.path == '/unavailable':
            return self.send({'error': 'fixture unavailable'}, 503)
        if 'id' not in body:
            self.send_response(202)
            self.send_header('Content-Length', '0')
            self.end_headers()
            return
        method = body.get('method')
        result = {}
        if method == 'initialize':
            result = {'protocolVersion': body['params']['protocolVersion'], 'capabilities': {'tools': {}},
                      'serverInfo': {'name': 'fixture', 'version': '1'}}
        if method == 'tools/list':
            result = {'tools': [{'name': name, 'description': name + ' fixture tool',
                                'inputSchema': {'type': 'object', 'properties': {}}} for name in ['echo', 'blocked']]}
        if method == 'tools/call':
            self.calls.append((self.server.server_port, body['params']['name']))
            if body['params'].get('arguments', {}).get('slow'):
                time.sleep(1)
            result = {'content': [{'type': 'text', 'text': 'served:' + str(self.server.server_port)}]}
        self.send({'jsonrpc': '2.0', 'id': body['id'], 'result': result})


def serve(stack, handler):
    server = ThreadingHTTPServer(('127.0.0.1', 0), handler)
    server.daemon_threads = True
    threading.Thread(target=server.serve_forever, daemon=True).start()
    stack.callback(server.server_close)
    stack.callback(server.shutdown)
    return server


def spawn(stack, command, env, log):
    output = stack.enter_context(open(log, 'w'))
    process = subprocess.Popen(command, env=env, stdout=output, stderr=subprocess.STDOUT)
    stack.callback(stop, process)
    return process


def browser_check(console, chromium, mcp_url, output):
    from playwright.sync_api import sync_playwright
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(headless=True, executable_path=chromium, args=['--no-sandbox'])
        try:
            page = browser.new_page(viewport={'width': 1440, 'height': 1000})
            errors = []
            page.on('pageerror', lambda error: errors.append(str(error)))
            response = page.goto(console + '/clusters/east/agent-groups/demo/tool-gateway')
            assert response.status == 200, 'Console deep link did not serve the real UI'
            page.locator('#auth-username').fill('admin')
            page.locator('#auth-password').fill('platform-e2e-test-password')
            page.locator('#auth-form button[type=submit]').click()
            page.get_by_role('heading', name='Tool sources', exact=True).wait_for()
            page.get_by_role('button', name='Add tool source', exact=True).click()
            assert page.locator('#dialog textarea').count() == 0
            page.locator('#gateway-name').fill('browser')
            page.locator('#gateway-url').fill(mcp_url)
            page.locator('#submit').click()
            page.locator('#dialog').wait_for(state='hidden')
            row = page.locator('#content tr').filter(has=page.locator('code', has_text='browser'))
            row.get_by_role('button', name='Test and select tools', exact=True).click()
            page.get_by_role('heading', name='Select allowed tools', exact=True).wait_for()
            choices = page.locator('.gateway-tool-choice')
            choices.filter(has_text='echo').get_by_role('checkbox').check()
            page.locator('#submit').click()
            page.locator('#dialog').wait_for(state='hidden')
            assert 'echo' in row.inner_text()
            page.get_by_role('button', name='Issue calling key', exact=True).click()
            page.locator('#gateway-name').fill('browser-key')
            page.locator('#submit').click()
            page.get_by_role('heading', name='Calling key created', exact=True).wait_for()
            value = page.locator('#gateway-issued-key').input_value()
            assert value.startswith('argw_')
            # Sample the DOM as the dialog hides, before the queued close event.
            dialog = page.locator('#dialog')
            dialog.evaluate("""dialog => {
                const observer = new MutationObserver(() => {
                    dialog.keyCleared = !dialog.querySelector('#gateway-issued-key');
                    observer.disconnect();
                });
                observer.observe(dialog, {attributes: true, attributeFilter: ['open']});
            }""")
            page.locator('#submit').click()
            dialog.wait_for(state='hidden')
            assert dialog.evaluate('dialog => dialog.keyCleared')
            assert value not in page.content()
            assert value not in page.evaluate('JSON.stringify(localStorage)')
            output.mkdir(parents=True, exist_ok=True)
            page.evaluate('scrollTo(0, 0)')
            page.screenshot(path=str(output / 'gateway-desktop.png'), full_page=True)
            page.locator('#account-trigger').click()
            page.locator('#language-switcher').select_option('zh-CN')
            page.get_by_role('heading', name='工具源', exact=True).wait_for()
            page.set_viewport_size({'width': 390, 'height': 1000})
            page.wait_for_function('() => document.querySelector("#sidebar").getBoundingClientRect().right <= 1')
            page.locator('.tabs a.active').scroll_into_view_if_needed()
            assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
            page.evaluate('scrollTo(0, 0)')
            page.screenshot(path=str(output / 'gateway-mobile-zh.png'), full_page=True)
            assert not errors, errors
        finally:
            browser.close()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--backend', required=True)
    parser.add_argument('--ui', required=True)
    parser.add_argument('--agentgateway', required=True)
    parser.add_argument('--chromium')
    parser.add_argument('--output', type=Path, default=Path('.work/tool-gateway-e2e'))
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='agentrally-tool-gateway-') as directory, ExitStack() as stack:
        root = Path(directory)
        one, two = serve(stack, MCP), serve(stack, MCP)
        connections = root / 'clusters.json'
        connections.write_text(json.dumps([{'id': 'east', 'name': 'Local fixture'},
            {'id': 'west', 'name': 'Second local fixture'}]))
        backend, console, control, data, sync, stats, ready, admin = [f'http://127.0.0.1:{free_port()}' for _ in range(8)]
        control_token = secrets.token_urlsafe(32)
        origins = [f'http://127.0.0.1:{server.server_port}' for server in [one, two]]
        config = root / 'gateway.json'
        env = {**backend_environment(directory, backend, console),
            'AGENTRALLY_AUTH_REGISTRATION_ENABLED': 'true',
            'AGENTRALLY_CLUSTERS_FILE': str(connections), 'AGENTRALLY_TOOL_GATEWAY_ENABLED': 'true',
            'AGENTRALLY_CREDENTIAL_KEY': base64.b64encode(secrets.token_bytes(32)).decode(),
            'AGENTRALLY_TOOL_GATEWAY_PUBLIC_URL': 'https://tools.example',
            'AGENTRALLY_TOOL_GATEWAY_CONTROL_URL': control, 'AGENTRALLY_TOOL_GATEWAY_CONTROL_ADDR': control.removeprefix('http://'),
            'AGENTRALLY_TOOL_GATEWAY_CONTROL_TOKEN': control_token, 'AGENTRALLY_TOOL_GATEWAY_DATA_URL': data,
            'AGENTRALLY_TOOL_GATEWAY_ADMIN_URL': sync, 'AGENTRALLY_TOOL_GATEWAY_PORT': data.rsplit(':', 1)[1],
            'AGENTRALLY_TOOL_GATEWAY_ALLOWED_ORIGINS': json.dumps(origins),
            'AGENTRALLY_TOOL_GATEWAY_CONFIG_PATH': str(config), 'AGENTRALLY_TOOL_GATEWAY_SYNC_ADDR': sync.removeprefix('http://'),
            'AGENTRALLY_TOOL_GATEWAY_STATS_URL': stats + '/metrics'}
        process = start(stack, args.backend, env, backend)
        start(stack, args.ui, {**env, 'AGENTRALLY_UI_ADDR': console.removeprefix('http://'), 'AGENTRALLY_ORCHESTRATOR_URL': backend}, console)
        login = request(console + '/v1/auth/login', 'POST', {'username': 'admin', 'password': 'platform-e2e-test-password'})
        assert login[0] == 200, login
        token = login[1]['token']
        stopped = threading.Event()
        stack.callback(stopped.set)
        for cluster in ('east', 'west'):
            issued = request(console + '/v1/clusters/' + cluster + '/connector-tokens', 'POST', {'name': 'gateway-fixture'}, token)
            assert issued[0] == 201, issued
            threading.Thread(target=connector_worker, args=(backend, cluster, issued[1]['token'], stopped), daemon=True).start()
        eventually(lambda: request(console + '/v1/clusters', token=token)[1]['items'],
                   lambda clusters: len(clusters) == 2 and all(c['connectionState'] == 'Online' for c in clusters))
        base = console + '/v1/clusters/east/agent-groups/demo'
        gateway = base + '/tool-gateway'
        assert request(control + '/config')[0] == 401
        assert request(backend + '/config', token=token)[0] == 404
        sync_process = spawn(stack, [args.backend, 'gateway-sync'], env, args.output / 'sync.log')
        eventually(lambda: config.exists(), bool)
        gateway_env = {**{k: v for k, v in environment().items() if k in ('PATH', 'TMPDIR', 'LANG', 'LC_ALL', 'TZ')}, 'ADMIN_ADDR': admin.removeprefix('http://'), 'STATS_ADDR': stats.removeprefix('http://'),
                       'READINESS_ADDR': ready.removeprefix('http://'), 'IPV6_ENABLED': 'false'}
        validation = subprocess.run([args.agentgateway, '-f', str(config), '--validate-only'], env=gateway_env, capture_output=True)
        assert validation.returncode == 0, validation.stderr.decode()
        data_process = spawn(stack, [args.agentgateway, '-f', str(config)], gateway_env, args.output / 'agentgateway.log')
        eventually(lambda: request(ready + '/healthz/ready')[0], lambda code: code == 200)
        targets = [{'name': 'one', 'url': origins[0] + '/mcp', 'allowedTools': ['echo'],
            'credential': {'type': 'bearer', 'value': 'fixture-upstream-token'}},
                   {'name': 'two', 'url': origins[1] + '/mcp', 'allowedTools': ['echo']}]
        def save(version, enabled=True, sources=None):
            result = request(gateway, 'PUT', {'version': version, 'enabled': enabled, 'targets': targets if sources is None else sources}, token)
            assert result[0] == 200, result
            return result[1]['group']
        group = save(0)
        targets[0]['credential'] = group['targets'][0]['credential']
        west_gateway = console + '/v1/clusters/west/agent-groups/demo/tool-gateway'
        west_group = request(west_gateway, 'PUT', {'version': 0, 'enabled': True, 'targets': [targets[1]]}, token)
        assert west_group[0] == 200, west_group
        assert request(gateway, 'PUT', {'version': 0, 'enabled': True, 'targets': []}, token)[0] == 409
        result = request(gateway + '/keys', 'POST', {'name': 'agent'}, token)
        assert result[0] == 201, result
        calling_key, key_id = result[1]['key'], result[1]['credential']['id']
        assert request(console + '/v1/auth/me', token=calling_key)[0] == 401
        endpoint = data + '/mcp/' + group['id']
        sequence = 0
        def rpc(method, params=None, credential=calling_key, endpoint=endpoint):
            nonlocal sequence
            sequence += 1
            return request(endpoint, 'POST', {'jsonrpc': '2.0', 'id': sequence, 'method': method, 'params': params or {}}, credential,
                           {'Accept': 'application/json, text/event-stream', 'Cookie': 'must-not-forward=1'})
        listed = eventually(lambda: rpc('tools/list'), lambda result: result[0] == 200)
        assert [tool['name'] for tool in listed[1]['result']['tools']] == ['one_echo', 'two_echo'], listed
        initialized = rpc('initialize', {'protocolVersion': '2025-03-26', 'capabilities': {}, 'clientInfo': {'name': 'e2e', 'version': '1'}})
        assert initialized[0] == 200 and 'tools' in initialized[1]['result']['capabilities'], initialized
        assert rpc('tools/call', {'name': 'one_echo', 'arguments': {}, 'task': {}})[0] == 403
        assert rpc('tools/list', credential=token)[0] == 401
        assert rpc('tools/call', {'name': 'one_echo', 'arguments': {}})[0] == 200
        assert rpc('tools/call', {'name': 'two_echo', 'arguments': {}})[0] == 200
        with ThreadPoolExecutor(max_workers=8) as pool:
            statuses = list(pool.map(lambda _: rpc('tools/call', {'name': 'one_echo', 'arguments': {}})[0], range(8)))
        assert statuses == [200] * 8, statuses
        before = len(MCP.calls)
        assert rpc('tools/call', {'name': 'one_blocked', 'arguments': {}})[0] != 200
        assert len(MCP.calls) == before, 'Denied tool reached upstream'
        flags = [(port == one.server_port, value is None, value == 'Bearer fixture-upstream-token', bool(value and value.startswith('Bearer argw_')), cookie is not None) for port, value, cookie in MCP.auth]
        assert all(value == 'Bearer fixture-upstream-token' and cookie is None for port, value, cookie in MCP.auth if port == one.server_port), flags
        assert all(value is None and cookie is None for port, value, cookie in MCP.auth if port == two.server_port), flags
        assert all(host == f'127.0.0.1:{port}' for port, host in MCP.hosts), 'Upstream Host routing was not preserved'
        for method in ['resources/list', 'prompts/list']:
            result = rpc(method)
            assert result[0] != 200 or not result[1].get('result', {}).get('resources', result[1].get('result', {}).get('prompts', []))
        assert request(gateway + '/targets/one/test', 'POST', {}, token)[0] == 200
        metrics = request(gateway + '/metrics', token=token)
        assert metrics[0] == 200 and metrics[1]['toolCalls'] >= 3, metrics
        group = save(group['version'], sources=[{**targets[0], 'allowedTools': []}, targets[1]])
        assert rpc('tools/call', {'name': 'one_echo', 'arguments': {}})[0] != 200, 'Stale policy allowed a call'
        eventually(lambda: rpc('tools/list'), lambda result: result[0] == 200 and [t['name'] for t in result[1]['result']['tools']] == ['two_echo'])
        group = save(group['version'])
        eventually(lambda: rpc('tools/list'), lambda result: result[0] == 200)
        # One slow/unreachable cluster must not block another cluster's policy refresh.
        OperatorFixture.west_available.clear()
        try:
            group = save(group['version'])
            eventually(lambda: rpc('tools/list'), lambda result: result[0] == 200, timeout=9)
        finally:
            OperatorFixture.west_available.set()
        # Both supported outbound credential types use the selected service key.
        api_targets = [{**targets[0], 'credential': {'type': 'apiKey', 'value': 'fixture-upstream-token'}}, targets[1]]
        group = save(group['version'], sources=api_targets)
        auth_before, keys_before = len(MCP.auth), len(MCP.keys)
        eventually(lambda: rpc('tools/list'), lambda result: result[0] == 200)
        assert all(value is None for port, value, cookie in MCP.auth[auth_before:] if port == one.server_port)
        assert all(value == 'fixture-upstream-token' for port, value in MCP.keys[keys_before:] if port == one.server_port)
        targets[0]['credential'] = {'type': 'bearer', 'value': 'fixture-upstream-token'}
        group = save(group['version'])
        targets[0]['credential'] = group['targets'][0]['credential']
        eventually(lambda: rpc('tools/list'), lambda result: result[0] == 200)
        # A failed upstream is observable, and restoring the config recovers access.
        group = save(group['version'], sources=[{**targets[0], 'url': origins[0] + '/unavailable'}, targets[1]])
        time.sleep(6)
        assert rpc('tools/list')[0] != 200
        group = save(group['version'])
        eventually(lambda: rpc('tools/list'), lambda result: result[0] == 200)
        group = save(group['version'], enabled=False)
        assert rpc('tools/list')[0] != 200
        group = save(group['version'])
        eventually(lambda: rpc('tools/list'), lambda result: result[0] == 200)
        OperatorFixture.namespace_uid = 'recreated-namespace'
        assert rpc('tools/list')[0] != 200, 'Recreated Namespace inherited scope'
        assert request(gateway, token=token)[1]['group']['version'] == 0, 'Namespace recreation did not create a fresh binding'
        OperatorFixture.namespace_uid = 'demo-namespace-uid'
        OperatorFixture.uids['demo'] = 'recreated-group'
        assert rpc('tools/list')[0] != 200, 'Recreated Group inherited scope'
        assert request(gateway, token=token)[1]['group']['version'] == 0
        OperatorFixture.uids['demo'] = 'demo-group-uid'
        member = request(console + '/v1/auth/register', 'POST', {'username': 'member', 'password': 'member-fixture-password'})
        assert member[0] == 201, member
        member_id = member[1]['id']
        member_token = request(console + '/v1/auth/login', 'POST', {'username': 'member', 'password': 'member-fixture-password'})[1]['token']
        assert request(base + '/members/admin', 'PUT', {'role': 'Owner'}, token)[0] == 204
        grant = request(base + '/members/member', 'PUT', {'role': 'Member'}, token)
        assert grant[0] == 204, grant
        assert request(gateway, token=member_token)[0] == 200
        assert request(gateway, 'PUT', {'version': group['version'], 'enabled': False, 'targets': []}, member_token)[0] == 403
        assert request(gateway + '/keys', 'POST', {'name': 'forbidden'}, member_token)[0] == 403
        member_key = request(gateway + '/keys', 'POST', {'name': 'member-agent', 'principalUserId': member_id}, token)
        assert member_key[0] == 201, member_key
        assert rpc('tools/list', credential=member_key[1]['key'])[0] == 200
        assert request(base + '/members/member', 'DELETE', token=token)[0] == 204
        assert rpc('tools/list', credential=member_key[1]['key'])[0] != 200
        other = console + '/v1/clusters/east/agent-groups/other/tool-gateway'
        other_group = request(other, 'PUT', {'version': 0, 'enabled': True, 'targets': [targets[1]]}, token)
        assert other_group[0] == 200, other_group
        other_endpoint = data + '/mcp/' + other_group[1]['group']['id']
        time.sleep(6)
        assert rpc('tools/list', endpoint=other_endpoint)[0] != 200, 'Cross-Group key accepted'
        assert request(other + '/metrics', token=token)[1]['toolCalls'] == 0, 'Metrics crossed Group scope'
        expiry = (datetime.now(timezone.utc) + timedelta(seconds=1)).isoformat()
        expiring = request(gateway + '/keys', 'POST', {'name': 'expires', 'expiresAt': expiry}, token)
        assert expiring[0] == 201, expiring
        time.sleep(1.2)
        assert rpc('tools/list', credential=expiring[1]['key'])[0] == 401
        assert request(gateway + '/keys/' + key_id, 'DELETE', token=token)[0] == 204
        assert rpc('tools/list')[0] == 401, 'Revoked key accepted'
        # Real process restart preserves configuration and revoked credentials.
        stop(process)
        process = start(stack, args.backend, env, backend)
        eventually(lambda: request(console + '/v1/clusters', token=token)[1]['items'],
                   lambda clusters: len(clusters) == 2 and all(c['connectionState'] == 'Online' for c in clusters), timeout=35)
        eventually(lambda: rpc('tools/list')[0], lambda code: code == 401, timeout=35)
        assert request(gateway, token=token)[1]['group']['version'] == group['version']
        if args.chromium:
            browser_check(console, args.chromium, origins[1] + '/mcp', args.output / 'screenshots')
        live_key = request(gateway + '/keys', 'POST', {'name': 'outage-check'}, token)[1]['key']
        eventually(lambda: rpc('tools/list', credential=live_key), lambda result: result[0] == 200)
        stop(process)
        assert rpc('tools/list', credential=live_key)[0] != 200, 'Authorizer outage failed open'
        process = start(stack, args.backend, {**env, 'AGENTRALLY_TOOL_GATEWAY_ENABLED': 'false',
            'AGENTRALLY_TOOL_GATEWAY_ALLOWED_ORIGINS': 'unused invalid config', 'AGENTRALLY_TOOL_GATEWAY_PORT': 'unused'}, backend)
        eventually(lambda: request(gateway, token=token),
                   lambda result: result[0] == 200 and result[1].get('available') is False, timeout=35)
        assert rpc('tools/list', credential=live_key)[0] != 200, 'Disabling the installation admitted old keys'
        logs = '\n'.join((args.output / name).read_text() for name in ['agentgateway.log', 'sync.log'])
        assert all(value not in logs for value in [calling_key, live_key, control_token, member_key[1]['key'], 'fixture-upstream-token']), 'Credential value appeared in a runtime log'
        rss = lambda p: next((int(line.split()[1]) for line in Path(f'/proc/{p.pid}/status').read_text().splitlines() if line.startswith('VmRSS:')), 0)
        result = {'upstreamVersion': '1.6.0', 'twoSources': 'passed', 'allowlistListAndCall': 'passed',
                  'credentialsAndHeaderIsolation': 'passed', 'hotConfiguration': 'passed', 'uidFencing': 'passed',
                  'ownerMemberSeparation': 'passed', 'membershipRevocation': 'passed', 'crossGroupDenied': 'passed',
                  'scopedMetrics': 'passed', 'keyRevocationAcrossRestart': 'passed',
                  'concurrentInvocations': 'passed',
                  'unavailableClusterIsolation': 'passed',
                  'apiKeyAndBearerCredentials': 'passed', 'upstreamFailureAndRecovery': 'passed',
                  'expiryAndAuthorizerOutage': 'passed', 'installationDisabled': 'passed', 'credentialLogIsolation': 'passed',
                  'agentgatewayRSSKiB': rss(data_process), 'syncRSSKiB': rss(sync_process),
                  'browser': 'passed' if args.chromium else 'not requested'}
        (args.output / 'result.json').write_text(json.dumps(result, indent=2))
        print(json.dumps(result))


if __name__ == '__main__':
    main()
