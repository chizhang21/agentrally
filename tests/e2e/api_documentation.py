"""Real-process backend check for accounts, API docs and removed routes.

Requires a local TCP listener. Does not create or access a Kubernetes cluster.
"""
import argparse
from contextlib import ExitStack
import json
import subprocess
import tempfile
from urllib.error import HTTPError
from urllib.request import Request, urlopen
from processes import backend_environment, free_port, start


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--orchestrator-binary', required=True)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix='agentrally-native-api-') as directory, ExitStack() as stack:
        base = f'http://127.0.0.1:{free_port()}'
        env = backend_environment(directory, base, base)
        start(stack, args.orchestrator_binary, env, base)
        document = json.load(urlopen(base + '/openapi.json'))
        assert '/operator-enrollments' not in document['paths']
        assert 'AgentInstance' in document['components']['schemas']
        assert 'AgentDefinition' in document['components']['schemas']
        assert 'AgentClaim' not in document['components']['schemas']
        assert '/clusters/{clusterId}/agent-groups/{groupName}/definitions' in document['paths']
        assert '/clusters/{clusterId}/agent-groups/{groupName}/instances' in document['paths']
        assert urlopen(base + '/docs/').status == 200
        assert json.load(urlopen(base + '/v1/auth/config'))['registrationEnabled'] is False
        signup = json.dumps({'username': 'visitor', 'password': 'visitor-test-password'}).encode()
        try:
            urlopen(Request(base + '/v1/auth/register', signup, {'Content-Type': 'application/json', 'Origin': base}))
            raise AssertionError('self-registration was allowed without opting in')
        except HTTPError as error:
            assert error.code == 403 and b'REGISTRATION_DISABLED' in error.read()
        credentials = json.dumps({'username': 'admin', 'password': 'platform-e2e-test-password'}).encode()
        login = json.load(urlopen(Request(base + '/v1/auth/login', credentials, {'Content-Type': 'application/json'})))
        headers = {'Authorization': 'Bearer ' + login['token']}
        assert json.load(urlopen(Request(base + '/v1/clusters', headers=headers))) == {'items': []}
        installed = json.load(urlopen(Request(base + '/v1/platform/config', headers=headers)))
        assert installed['e2b']['enabled'] is False
        try:
            urlopen(Request(base + '/v1/e2b/bindings', b'{}',
                            {**headers, 'Content-Type': 'application/json'}))
            raise AssertionError('unavailable execution admitted a new binding')
        except HTTPError as error:
            assert error.code == 503
        unsupported = {**env, 'AGENTRALLY_E2B_ENABLED': 'true',
                       'AGENTRALLY_SQLITE_PATH': directory + '/unsupported.db'}
        result = subprocess.run([args.orchestrator_binary], env=unsupported,
                                capture_output=True, text=True, timeout=15)
        assert result.returncode != 0 and 'execution access is unavailable' in result.stderr
        for path in ['/v1/operations', '/v1/operator-enrollments', '/internal/v1/spokes/register']:
            try:
                urlopen(Request(base + path, headers=headers))
                raise AssertionError('removed route is still present: ' + path)
            except HTTPError as error:
                assert error.code == 404
        print(json.dumps({'accounts': 'passed', 'nativeOpenAPI': 'passed', 'docs': 'passed',
                          'removedRoutes': 'passed', 'unavailableExecutionRejected': 'passed'}))

if __name__ == '__main__':
    main()
