"""Local-process check of the released orchestrator/UI proxy and session contract."""
import argparse
from contextlib import ExitStack
from http.cookiejar import CookieJar
import json
import http.client
import socket
import tempfile
import time
from urllib.error import HTTPError
from urllib.request import HTTPCookieProcessor, Request, build_opener, urlopen


from processes import backend_environment, free_port, start, stop


def check_slow_auth_bodies(backend):
    """Incomplete anonymous JSON must neither take bcrypt slots nor live forever."""
    port = int(backend.rsplit(':', 1)[1])
    with ExitStack() as stack:
        pending = []
        for _ in range(2):
            connection = socket.create_connection(('127.0.0.1', port), timeout=8)
            stack.callback(connection.close)
            connection.sendall((f'POST /v1/auth/login HTTP/1.1\r\nHost: 127.0.0.1:{port}\r\n'
                                'Content-Type: application/json\r\nContent-Length: 200\r\n\r\n{').encode())
            pending.append(connection)
        time.sleep(.1)
        credentials = json.dumps({'username': 'admin', 'password': 'platform-e2e-test-password'}).encode()
        with urlopen(Request(backend + '/v1/auth/login', credentials,
                             {'Content-Type': 'application/json'}), timeout=3) as response:
            assert response.status == 200, 'Slow anonymous bodies blocked a valid login'
        for connection in pending:
            response = http.client.HTTPResponse(connection)
            response.begin()
            assert response.status == 408, 'Incomplete credential body outlived its read deadline'
            assert json.loads(response.read())['error']['code'] == 'REQUEST_TIMEOUT'
            response.close()


def check_session(console):
    cookies = CookieJar()
    client = build_opener(HTTPCookieProcessor(cookies))
    credentials = json.dumps({'username': 'admin', 'password': 'platform-e2e-test-password'}).encode()
    login = json.load(client.open(Request(console + '/v1/auth/login', credentials,
        {'Content-Type': 'application/json', 'Origin': console}), timeout=5))
    assert any(cookie.name == 'agentrally_session' for cookie in cookies), 'renamed session cookie missing'
    assert json.load(client.open(console + '/v1/auth/me', timeout=5))['user']['username'] == 'admin'
    assert json.load(client.open(console + '/v1/clusters', timeout=5)) == {'items': []}
    return client, login, cookies


def expect_status(client, request, status):
    try:
        with client.open(request, timeout=5) as response:
            actual = response.status
    except HTTPError as error:
        actual = error.code
    assert actual == status, (getattr(request, 'full_url', request), actual, status)


def logout(client, console, login):
    response = client.open(Request(console + '/v1/auth/logout', b'',
        {'Origin': console, 'X-CSRF-Token': login['csrfToken']}), timeout=5)
    assert response.status == 204
    try:
        client.open(console + '/v1/clusters', timeout=5)
        raise AssertionError('logged-out console session retained access')
    except HTTPError as error:
        assert error.code == 401


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--orchestrator-binary', required=True)
    parser.add_argument('--ui-binary', required=True)
    args = parser.parse_args()
    backend_port = free_port()
    console_port = free_port()
    while console_port == backend_port:
        console_port = free_port()
    backend = f'http://127.0.0.1:{backend_port}'
    console = f'http://127.0.0.1:{console_port}'
    with tempfile.TemporaryDirectory(prefix='agentrally-platform-e2e-') as directory, ExitStack() as stack:
        env = backend_environment(directory, backend, console)
        env['AGENTRALLY_AUTH_REGISTRATION_ENABLED'] = 'true'
        process = start(stack, args.orchestrator_binary, env, backend)
        start(stack, args.ui_binary, {**env, 'AGENTRALLY_UI_ADDR': f'127.0.0.1:{console_port}',
            'AGENTRALLY_ORCHESTRATOR_URL': backend}, console)
        assert 'AgentRally' in urlopen(console + '/', timeout=5).read().decode()
        check_slow_auth_bodies(backend)
        check_slow_auth_bodies(console)
        client, login, cookies = check_session(console)
        for path in ['/clusters/east/definitions', '/clusters/east/events',
                     '/clusters/east/agent-groups/demo/definitions/worker']:
            with urlopen(console + path, timeout=5) as response:
                assert response.status == 200 and b'id="platform-nav"' in response.read()
        for path in ['/internal/v1/spokes/register', '/missing.js']:
            expect_status(client, console + path, 404)
        expect_status(client, Request(console + '/v1/auth/logout', b'', {'Origin': console}), 403)
        expect_status(client, Request(console + '/v1/auth/logout', b'',
            {'Origin': 'https://untrusted.example', 'X-CSRF-Token': login['csrfToken']}), 403)
        # Exercise durable account/session behavior through HTTP across a real restart.
        username = 'durable-user'
        user_password = 'durable-user-test-password'
        register = Request(console + '/v1/auth/register',
            json.dumps({'username': username, 'password': user_password}).encode(),
            {'Content-Type': 'application/json', 'Origin': console})
        assert client.open(register, timeout=5).status == 201
        identity = json.load(client.open(console + '/v1/auth/me', timeout=5))['user']['id']
        stop(process)
        process = start(stack, args.orchestrator_binary, env, backend)
        me = json.load(client.open(console + '/v1/auth/me', timeout=5))
        assert me['user']['id'] == identity and me['csrfToken'] == login['csrfToken']
        fresh = build_opener(HTTPCookieProcessor(CookieJar()))
        member = json.load(fresh.open(Request(console + '/v1/auth/login',
            json.dumps({'username': username, 'password': user_password}).encode(),
            {'Content-Type': 'application/json', 'Origin': console}), timeout=5))
        expect_status(fresh, console + '/v1/users', 403)
        assert not member['user']['platformAdmin']
        # Retain the old bearer token to prove server-side revocation, not cookie clearing.
        token = login['token']
        logout(client, console, login)
        stop(process)
        start(stack, args.orchestrator_binary, env, backend)
        expect_status(client, Request(console + '/v1/auth/me',
            headers={'Authorization': 'Bearer ' + token}), 401)
        logout(fresh, console, member)
        print(json.dumps({'consoleProxy': 'passed', 'renamedSession': 'passed', 'csrfLogout': 'passed', 'slowCredentialBodies': 'passed', 'originRejected': 'passed', 'deepLinks': 'passed', 'accountAndSessionRestart': 'passed', 'durableRevocation': 'passed', 'memberCannotAdminister': 'passed'}))


if __name__ == '__main__':
    main()
