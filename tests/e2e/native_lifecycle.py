"""Real browser -> Go UI -> backend -> restricted SA -> Operator/Core -> PVC.

Run only inside scripts/test-native-kind.sh, against its disposable local cluster.
No Kubernetes API, controller or browser network fixtures are used here.
"""
import argparse
from contextlib import ExitStack
import copy
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
import time
import traceback
from urllib.parse import urlparse

from playwright.sync_api import sync_playwright
from processes import ROOT, backend_environment, free_port, start


def wait(label, check, timeout=180):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        result = check()
        if result:
            print(label + ': passed', flush=True)
            return result
        time.sleep(.5)
    raise AssertionError(label + ': timed out')


def ready(obj):
    return any(c['type'] == 'Ready' and c['status'] == 'True'
               and c.get('observedGeneration') == obj['metadata']['generation']
               for c in obj.get('status', {}).get('conditions', []))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--kubeconfig', required=True)
    parser.add_argument('--runtime-image', required=True)
    parser.add_argument('--orchestrator-binary', required=True)
    parser.add_argument('--ui-binary', required=True)
    parser.add_argument('--chromium')
    parser.add_argument('--output', required=True)
    args = parser.parse_args()
    os.umask(0o077)
    output = Path(args.output); output.mkdir(parents=True, exist_ok=True)
    # Refuse inherited/shared deployment targets even if accidentally invoked by hand.
    context = subprocess.check_output(['kubectl', '--kubeconfig', args.kubeconfig,
                                       'config', 'current-context'], text=True).strip()
    kube = ['kubectl', '--kubeconfig', args.kubeconfig, '--context', context]
    raw_config = json.loads(subprocess.check_output(kube + ['config', 'view', '--minify', '--raw', '--flatten', '-o', 'json']))
    server = raw_config['clusters'][0]['cluster']['server']
    assert context.startswith('kind-agentrally-native-') and urlparse(server).hostname == '127.0.0.1', 'isolated kind target required'

    def command(*parts, data=None, check=True):
        return subprocess.run(kube + list(parts), input=None if data is None else json.dumps(data),
                              capture_output=True, text=True, check=check, timeout=210)

    def kget(*parts):
        return json.loads(command(*parts, '-o', 'json').stdout)

    suffix = secrets.token_hex(4)
    account = 'native-e2e-' + suffix
    group_name = 'native-e2e-' + suffix
    ns = 'agentrally-' + group_name
    role = (ROOT / 'deploy/rbac/orchestrator.yaml').read_text().replace('agentrally-backend-client', account)
    subprocess.run(kube + ['-n', 'agentrally-system', 'apply', '-f', '-'], input=role, text=True, check=True,
                   stdout=subprocess.DEVNULL)
    try:
        token = command('-n', 'agentrally-system', 'create', 'token', account, '--duration=30m').stdout.strip()
        for verb, resource_name, allowed in [('get', 'pods', 'no'), ('update', 'sandboxes.agents.x-k8s.io', 'no'),
                                             ('create', 'agentinstances.arally.io', 'yes')]:
            result = command('-n', 'agentrally-system', 'auth', 'can-i', verb, resource_name,
                             '--as=system:serviceaccount:agentrally-system:' + account, check=False)
            assert result.stdout.strip() == allowed, (verb, resource_name)
        with tempfile.TemporaryDirectory(prefix='agentrally-native-kind-') as directory, ExitStack() as stack:
            directory = Path(directory)
            cfg = copy.deepcopy(raw_config)
            cfg['users'] = [{'name': 'backend', 'user': {'token': token}}]
            cfg['contexts'][0]['context']['user'] = 'backend'
            connection = directory / 'backend.kubeconfig'; connection.write_text(json.dumps(cfg))
            clusters = directory / 'clusters.json'
            clusters.write_text(json.dumps([{'id': 'kind', 'name': 'Isolated native kind',
                                             'kubeconfig': str(connection), 'context': context}]))
            backend = f'http://127.0.0.1:{free_port()}'
            console = f'http://127.0.0.1:{free_port()}'
            assert backend != console
            env = backend_environment(directory, backend, console)
            env['AGENTRALLY_CLUSTERS_FILE'] = str(clusters)
            start(stack, args.orchestrator_binary, env, backend)
            start(stack, args.ui_binary, {**env, 'AGENTRALLY_UI_ADDR': console.removeprefix('http://'),
                                         'AGENTRALLY_ORCHESTRATOR_URL': backend}, console)
            with sync_playwright() as pw, ExitStack() as browser_stack:
                browser = pw.chromium.launch(headless=True, executable_path=args.chromium, args=['--no-sandbox'])
                browser_stack.callback(browser.close)
                ctx = browser.new_context(viewport={'width': 1440, 'height': 1000})
                ctx.add_init_script("localStorage.setItem('agentrally.console.language','en')")
                page = ctx.new_page(); page.set_default_timeout(20000)
                errors = []; page.on('pageerror', lambda error: errors.append(str(error)))
                page.goto(console + '/login')
                page.locator('#auth-username').fill('admin')
                page.locator('#auth-password').fill('platform-e2e-test-password')
                page.locator('#auth-form button').click(); page.wait_for_url('**/overview')
                csrf = ctx.request.get(console + '/v1/auth/me').json()['csrfToken']
                headers = {'Origin': console, 'X-CSRF-Token': csrf}

                def request(method, path, body=None, status=200, extra=None):
                    response = ctx.request.fetch(console + path, method=method, data=body,
                                                 headers={**headers, **(extra or {})})
                    assert response.status == status, (method, path, response.status, response.text()[:300])
                    return response.json() if status != 204 else None

                gp = '/v1/clusters/kind/agent-groups/' + group_name
                gui = '/clusters/kind/agent-groups/' + group_name
                owned_uid = None
                try:
                    page.goto(console + '/clusters/kind/agent-groups')
                    page.locator('[data-action=create-group]').click()
                    page.locator('[name=name]').fill(group_name)
                    page.locator('#submit').click(); page.locator('dialog').wait_for(state='hidden')
                    group = request('GET', gp)['resource']; owned_uid = group['metadata']['uid']
                    last_group_conditions = None
                    def group_ready():
                        nonlocal last_group_conditions
                        current = request('GET', gp)['resource']
                        conditions = current.get('status', {}).get('conditions', [])
                        if conditions != last_group_conditions:
                            print('Group conditions: ' + json.dumps(conditions), flush=True)
                            last_group_conditions = conditions
                        return ready(current)
                    wait('Group namespace ready', group_ready)
                    assert request('GET', gp)['resource']['status']['namespace'] == ns

                    # Native resources are exercised below through the actual UI/API.
                    obj = {'apiVersion': 'arally.io/v1alpha1', 'kind': 'AgentInstance',
                           'metadata': {'name': 'invalid-mode', 'namespace': ns},
                           'spec': {'agentGroupRef': {'name': group_name},
                                    'definitionRef': {'name': 'worker'}, 'operatingMode': 'Idle'}}
                    rejected = command('create', '--dry-run=server', '--validate=strict', '-f', '-', data=obj, check=False)
                    assert rejected.returncode and 'Unsupported value' in rejected.stderr, 'invalid mode accepted'
                    print('Actual CRDs rejected an invalid operating mode: passed', flush=True)

                    page.goto(console + gui + '/definitions')
                    page.locator('[data-action=create-definition]').click()
                    page.locator('[name=name]').fill('worker')
                    page.locator('[name=image]').fill(args.runtime_image)
                    page.locator('details').filter(has=page.locator('#settings-command')).locator('summary').first.click()
                    page.get_by_role('button', name='Add command', exact=True).click()
                    page.locator('#settings-command input').fill('/bin/sleep')
                    page.get_by_role('button', name='Add argument', exact=True).click()
                    page.locator('#settings-args input').fill('3600')
                    page.get_by_role('button', name='Add environment variable', exact=True).click()
                    page.locator('[data-env-field=name][data-index="0"]').fill('TEST_REVISION')
                    page.locator('[data-env-field=value][data-index="0"]').fill('v1')
                    page.locator('[name=workspaceEnabled]').check()
                    page.locator('[name=workspaceSize]').fill('1Gi')
                    page.locator('[name=workspaceStorageClass]').select_option('standard')
                    page.locator('#submit').click(); page.wait_for_url('**/definitions/worker')
                    dp = gp + '/definitions/worker'
                    definition = wait('Definition publication', lambda: (lambda d: d if ready(d) else None)(request('GET', dp)['resource']))
                    page.reload(); page.locator('[data-action=create-instance]').click()
                    page.locator('[name=name]').fill('private')
                    page.locator('[name=createOnly]').check()
                    assert page.locator('[name=operatingMode]').count() == 0
                    page.locator('#submit').click(); page.wait_for_url('**/instances/private')
                    ip = gp + '/instances/private'
                    original = request('GET', ip)['resource']
                    assert original['spec']['operatingMode'] == 'Suspended'
                    assert not original.get('status', {}).get('sandboxName')
                    assert not kget('-n', ns, 'get', 'pods,pvc')['items']
                    page.get_by_role('button', name='Start', exact=True).click()

                    def instance_ready(path):
                        obj = request('GET', path)['resource']
                        return obj if ready(obj) else None

                    instance = wait('Private instance started', lambda: instance_ready(ip))
                    assert instance['status']['definition']['uid'] == definition['metadata']['uid']
                    assert instance['status']['definition']['revision'] == definition['status']['currentRevision']
                    pvc_name = instance['status']['volumeClaims']['agentrally-workspace']
                    pvc = kget('-n', ns, 'get', 'pvc', pvc_name)
                    assert pvc['status']['phase'] == 'Bound' and pvc['metadata']['ownerReferences']

                    def execution(obj, program):
                        return command('-n', ns, 'exec', obj['status']['podName'], '--', 'python3', '-c', program).stdout

                    marker = 'native-lifecycle-file'
                    execution(instance, "from pathlib import Path; Path('/workspace/marker').write_text('" + marker + "')")
                    assert execution(instance, "from pathlib import Path; print(Path('/workspace/marker').read_text())").strip() == marker
                    # A real controller has advanced RV; a stale client cannot undo Start.
                    request('PUT', ip, {'resourceVersion': original['metadata']['resourceVersion'], 'spec': original['spec']}, status=409)
                    assert request('GET', ip)['resource']['spec']['operatingMode'] == 'Running'
                    page.reload(); page.locator('[data-action=suspend]').click()
                    wait('Suspend removes execution Pod', lambda: not kget('-n', ns, 'get', 'pods')['items'])
                    assert kget('-n', ns, 'get', 'pvc', pvc_name)['metadata']['uid'] == pvc['metadata']['uid']
                    page.reload(); page.locator('[data-action=resume]').click()
                    instance = wait('Resume ready', lambda: instance_ready(ip))
                    assert instance['status']['volumeClaims']['agentrally-workspace'] == pvc_name
                    assert kget('-n', ns, 'get', 'pvc', pvc_name)['metadata']['uid'] == pvc['metadata']['uid']
                    assert execution(instance, "from pathlib import Path; print(Path('/workspace/marker').read_text())").strip() == marker
                    page.reload(); page.locator('#more-actions > summary').click(); page.locator('[data-action=delete-instance]').click()
                    page.locator('#submit').click(); page.locator('dialog').wait_for(state='hidden')
                    wait('Private Instance/Pod/PVC cleanup', lambda: not kget('-n', ns, 'get', 'agentinstances,pods,pvc')['items'])

                    external = {'apiVersion': 'v1', 'kind': 'PersistentVolumeClaim', 'metadata': {'name': 'retained', 'namespace': ns},
                                'spec': {'accessModes': ['ReadWriteOnce'], 'storageClassName': 'standard', 'resources': {'requests': {'storage': '1Gi'}}}}
                    command('create', '-f', '-', data=external)
                    page.goto(console + gui + '/instances')
                    page.locator('[data-action=create-instance]').click()
                    page.locator('[name=name]').fill('retained')
                    page.locator('[name=definitionName]').select_option('worker')
                    page.locator('[name=workspaceSource]').select_option('existing')
                    page.locator('[name=existingClaimName]').select_option('retained')
                    page.locator('#submit').click(); page.wait_for_url('**/instances/retained')
                    ip = gp + '/instances/retained'
                    instance = wait('External PVC instance ready', lambda: instance_ready(ip))
                    old_pin = instance['status']['definition']['revision']; old_pod_uid = instance['status']['podUID']
                    external = kget('-n', ns, 'get', 'pvc', 'retained')
                    assert not external['metadata'].get('ownerReferences')
                    assert instance['status']['workspace']['uid'] == external['metadata']['uid']
                    execution(instance, "from pathlib import Path; Path('/workspace/marker').write_text('" + marker + "')")
                    page.goto(console + gui + '/definitions/worker')
                    page.locator('[data-action=edit-definition]').click()
                    page.locator('details').filter(has=page.locator('#settings-environment')).locator('summary').first.click()
                    page.locator('[data-env-field=value][data-index="0"]').fill('v2')
                    page.locator('#submit').click(); page.locator('dialog').wait_for(state='hidden')
                    latest = wait('New immutable revision published', lambda: (lambda d: d if ready(d) and d['status']['currentRevision'] != old_pin else None)(request('GET', dp)['resource']))
                    unchanged = request('GET', ip)['resource']
                    assert unchanged['status']['definition']['revision'] == old_pin and unchanged['status']['podUID'] == old_pod_uid
                    assert execution(unchanged, "import os; print(os.getenv('TEST_REVISION'))").strip() == 'v1'
                    page.goto(console + gui + '/instances/retained')
                    page.locator('#more-actions > summary').click()
                    page.locator('[data-action=restart]').click(); page.locator('#submit').click()
                    page.locator('dialog').wait_for(state='hidden')
                    instance = wait('Restart preserves accepted revision', lambda: (lambda obj: obj if obj and obj['status']['definition']['revision'] == old_pin and obj['status']['podUID'] != old_pod_uid else None)(instance_ready(ip)))
                    assert execution(instance, "import os; print(os.getenv('TEST_REVISION'))").strip() == 'v1'
                    old_pod_uid = instance['status']['podUID']
                    page.reload(); page.locator('#more-actions > summary').click()
                    page.locator('[data-action=upgrade]').click(); page.locator('#submit').click()
                    page.locator('dialog').wait_for(state='hidden')
                    instance = wait('Explicit upgrade selects latest revision', lambda: (lambda obj: obj if obj and obj['status']['definition']['revision'] == latest['status']['currentRevision'] and obj['status']['podUID'] != old_pod_uid else None)(instance_ready(ip)))
                    assert execution(instance, "import os; print(os.getenv('TEST_REVISION'))").strip() == 'v2'
                    assert execution(instance, "from pathlib import Path; print(Path('/workspace/marker').read_text())").strip() == marker
                    retained = kget('-n', ns, 'get', 'pvc', 'retained')
                    assert retained['metadata']['uid'] == external['metadata']['uid'] and not retained['metadata'].get('ownerReferences')

                    # An unrelated local account cannot see the live Group or instance.
                    outsider = browser.new_context()
                    credentials = {'username': 'outsider', 'password': 'outsider-fixture-password'}
                    assert outsider.request.post(console + '/v1/auth/register', data=credentials, headers={'Origin': console}).status == 201
                    assert outsider.request.post(console + '/v1/auth/login', data=credentials, headers={'Origin': console}).status == 200
                    assert outsider.request.get(console + gp).status == 403
                    assert outsider.request.get(console + ip).status == 403
                    assert outsider.request.get(console + '/v1/clusters/kind/agent-groups').json()['items'] == []
                    outsider.close()
                    page.reload(); page.locator('#more-actions > summary').click(); page.locator('[data-action=delete-instance]').click()
                    page.locator('#submit').click(); page.locator('dialog').wait_for(state='hidden')
                    wait('External instance cleanup', lambda: not kget('-n', ns, 'get', 'agentinstances,pods')['items'])
                    retained = kget('-n', ns, 'get', 'pvc', 'retained')
                    assert retained['metadata']['uid'] == external['metadata']['uid'] and not retained['metadata'].get('ownerReferences')
                    command('-n', ns, 'delete', 'pvc', 'retained', '--wait=true', '--timeout=90s')
                    page.goto(console + gui + '/definitions/worker')
                    page.locator('#more-actions > summary').click()
                    page.locator('[data-action=delete-definition]').click(); page.locator('#submit').click()
                    page.locator('dialog').wait_for(state='hidden')
                    wait('Definition cleanup', lambda: not kget('-n', ns, 'get', 'agentdefinitions')['items'])
                    page.goto(console + '/clusters/kind/events')
                    page.locator('.discovery-events-card').wait_for()
                    page.screenshot(path=str(output / 'native-events.png'), full_page=True)
                    assert not errors, errors
                    evidence = {'invalidModeRejected': True, 'createOnlyStart': True, 'staleRVRejected': True,
                                'privatePVCWriteSuspendResume': True, 'privateCleanup': True,
                                'restartPreservesRevision': True, 'definitionPinnedUntilUpgrade': True, 'externalPVCUpgradeKeepsDataAndUID': True,
                                'externalPVCNeverAdoptedOrDeleted': True, 'unauthorizedAccountDenied': True,
                                'browserErrors': errors, 'backendCannotReadPods': True}
                    # Leave a live execution behind as an interrupted workflow would.
                    # The same finally block must remove dependencies before the Group;
                    # a Group-only cleanup would stick at GroupInUse and fail this run.
                    request('POST', gp + '/definitions', {'name': 'worker', 'spec': definition['spec']}, status=201)
                    wait('Cleanup fixture Definition published', lambda: ready(request('GET', dp)['resource']))
                    request('POST', gp + '/instances', {'name': 'private', 'spec': {
                        'agentGroupRef': {'name': group_name}, 'definitionRef': {'name': 'worker'},
                        'operatingMode': 'Running'}}, status=201)
                    wait('Cleanup fixture execution running', lambda: instance_ready(gp + '/instances/private'))
                    evidence['cleanupWithActiveExecution'] = True
                except Exception:
                    # Preserve the original failure even if resource cleanup fails later.
                    traceback.print_exc()
                    diagnostics = command('get', 'agentgroups,agentdefinitions,agentinstances,clustercapabilities', '-A', '-o', 'json', check=False)
                    (output / 'native-resources.json').write_text(diagnostics.stdout)
                    page.screenshot(path=str(output / 'native-failure.png'), full_page=True)
                    raise
                finally:
                    if owned_uid:
                        current = request('GET', gp)['resource']
                        assert current['metadata']['uid'] == owned_uid, 'refuse replacement Group cleanup'
                        # Group cleanup intentionally waits for its Definitions/Instances.
                        # Unwind even partially completed test cases in dependency order.
                        for plural, names in [('instances', {'private', 'retained'}), ('definitions', {'worker'})]:
                            collection = gp + '/' + plural
                            for view in request('GET', collection)['items']:
                                obj = view['resource']; name = obj['metadata']['name']; uid = obj['metadata']['uid']
                                assert name in names and obj['metadata']['namespace'] == ns
                                path = collection + '/' + name
                                for attempt in range(10):
                                    obj = request('GET', path)['resource']
                                    assert obj['metadata']['uid'] == uid, 'refuse replacement cleanup'
                                    response = ctx.request.delete(console + path, headers={**headers, 'If-Match': '"' + obj['metadata']['resourceVersion'] + '"'})
                                    if response.status != 409:
                                        assert response.status in (200, 202, 204), response.status
                                        break
                                else:
                                    raise AssertionError('Resource cleanup remained conflicted')
                            wait('Failure-safe ' + plural + ' cleanup', lambda: not request('GET', collection)['items'])
                        # RV+UID-fenced API deletion cleans only this run's exact Group.
                        current = request('GET', gp)['resource']
                        assert current['metadata']['uid'] == owned_uid
                        for attempt in range(10):
                            response = ctx.request.delete(console + gp, headers={**headers, 'If-Match': '"' + current['metadata']['resourceVersion'] + '"'})
                            if response.status != 409:
                                assert response.status in (200, 202, 204), response.status
                                break
                            current = request('GET', gp)['resource']
                            assert current['metadata']['uid'] == owned_uid
                        else:
                            raise AssertionError('Group cleanup remained conflicted')
                        wait('Owned namespace cleanup', lambda: not kget('get', 'namespaces', '--field-selector=metadata.name=' + ns)['items'])
                    request('POST', '/v1/auth/logout', status=204)
                evidence['cleanedUp'] = True
                (output / 'native-evidence.json').write_text(json.dumps(evidence, indent=2))
                print(json.dumps(evidence), flush=True)
    finally:
        command('-n', 'agentrally-system', 'delete', 'serviceaccount', account, '--ignore-not-found')
        command('delete', 'clusterrole,clusterrolebinding', account, '--ignore-not-found')


if __name__ == '__main__':
    main()
