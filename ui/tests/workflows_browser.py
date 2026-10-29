"""Creation, observation and failure UX through real UI assets and fixture APIs."""
import argparse
import copy
import json
import sys
from email.message import Message
from io import BytesIO
from pathlib import Path
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright, expect
import browser_fixture as fixture
sys.path.insert(0, str(Path(__file__).resolve().parents[2] / 'tests/e2e'))
from processes import console_server


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--chromium', required=True)
    parser.add_argument('--screenshots', required=True)
    args = parser.parse_args()
    output = Path(args.screenshots)
    output.mkdir(parents=True, exist_ok=True)
    settings = {'failure': 0, 'gateway': False}
    requests = []
    errors = []
    with console_server() as base, sync_playwright() as pw:
        browser = pw.chromium.launch(headless=True, executable_path=args.chromium, args=['--no-sandbox'])
        try:
            context = browser.new_context(viewport={'width': 1440, 'height': 1000})
            def transport(route):
                req = route.request
                path = urlparse(req.url).path
                requests.append(path)
                if path == '/v1/platform/config':
                    return route.fulfill(json={'toolGateway': {'enabled': settings['gateway']}, 'e2b': {'enabled': False}})
                if settings['failure'] and path.endswith('/instances/agent'):
                    return route.fulfill(status=settings['failure'], json={'error': {'message': 'Fixture access unavailable'}})
                handler = object.__new__(fixture.Handler)
                handler.path = req.url
                handler.command = req.method
                handler.headers = Message()
                for key, value in req.headers.items(): handler.headers[key] = value
                body = (req.post_data or '').encode()
                handler.headers['Content-Length'] = str(len(body))
                handler.rfile = BytesIO(body)
                handler.send = lambda value, status=200, mime='application/json': route.fulfill(status=status, content_type=mime, body=value if isinstance(value, str) else json.dumps(value))
                if req.method == 'GET': handler.do_GET()
                else: handler.mutation()
            context.route(base + '/v1/**', transport)
            page = context.new_page()
            page.on('pageerror', lambda error: errors.append(str(error)))
            agent_path = '/clusters/east/agent-groups/demo/instances/agent'
            page.goto(base + agent_path)
            page.locator('#configuration-revisions > summary').click()
            page.locator('#technical-details > summary').click()
            assert not page.locator('#sidebar a[href="/sdk-access"]').count()
            assert not page.locator('#sidebar a[href^="/tool-gateways"]').count()
            requests.clear()
            fixture.instances['demo/agent']['metadata']['resourceVersion'] = '2'
            # Wait for actual background polling, with a changed render result.
            page.wait_for_function("() => document.querySelector('#configuration-revisions .details > div:last-child dd').textContent.trim() === '2'", timeout=20000)
            assert page.locator('#configuration-revisions').evaluate('(node) => node.open')
            assert page.locator('#technical-details').evaluate('(node) => node.open')
            assert '/v1/platform/config' not in requests and '/v1/clusters' not in requests
            settings['failure'] = 503
            page.locator('#data-warning').wait_for(state='visible', timeout=20000)
            assert 'Showing the last observation' in page.locator('#data-warning').inner_text()
            assert page.locator('#configuration-revisions').is_visible()
            assert page.locator('[data-action=edit-instance]').is_disabled()
            settings['failure'] = 0
            page.locator('[data-action=refresh]').click()
            page.wait_for_function("() => !document.querySelector('[data-action=edit-instance]').disabled")
            assert page.locator('#configuration-revisions').evaluate('(node) => node.open')
            settings['failure'] = 403
            page.locator('[data-action=refresh]').click()
            page.locator('#alert').wait_for(state='visible')
            assert not page.locator('#content .details').count(), 'Permission failures must clear protected data'
            settings['failure'] = 0
            print('refresh preservation and failure handling passed', flush=True)

            # Create a template from the collection and preserve its draft through Secret creation.
            page.goto(base + '/definitions?cluster=east')
            page.locator('[data-action=create-definition]').click()
            page.locator('#field-scope').select_option('east/demo')
            page.locator('#submit').click()
            page.locator('#settings-image').wait_for()
            page.locator('#settings-name').fill('workflow-template')
            page.locator('#settings-image').fill('example/workflow:v1')
            page.locator('[data-env-action=add]').click()
            page.locator('[data-env-field=name]').fill('ACCESS_TOKEN')
            page.locator('[data-env-field=source]').select_option('secret')
            page.locator('[data-env-action=create-secret]').click()
            page.locator('#new-secret-name').fill('draft-cancel')
            page.locator('#secret-dialog button[type=button]').click()
            assert page.locator('#settings-name').input_value() == 'workflow-template'
            assert page.locator('[data-env-field=name]').input_value() == 'ACCESS_TOKEN'
            page.locator('[data-env-action=create-secret]').click()
            page.locator('#new-secret-name').fill('workflow-secret')
            page.locator('#new-secret-key').fill('token')
            page.locator('#new-secret-value').fill('fixture-inline-secret')
            page.locator('#secret-dialog button[type=submit]').click()
            page.locator('#secret-dialog').wait_for(state='detached')
            assert page.locator('[data-env-field=secretName]').input_value() == 'workflow-secret'
            assert page.locator('[data-env-field=secretKey]').input_value() == 'token'
            assert 'fixture-inline-secret' not in page.content()
            page.locator('details').filter(has=page.locator('#settings-probeKind')).locator('summary').first.click()
            page.locator('#settings-probeKind').select_option('http')
            page.locator('#settings-probePort').fill('8080')
            page.locator('details').filter(has=page.locator('#settings-prewarmReplicas')).locator('summary').first.click()
            page.locator('#settings-prewarmReplicas').fill('2')
            page.locator('#submit').click()
            page.wait_for_url('**/definitions/workflow-template')
            created = fixture.definitions['demo/workflow-template']['spec']
            assert created['prewarming'] == {'replicas': 2}
            assert created['container']['readinessProbe']['httpGet'] == {'port': 8080, 'path': '/ready'}
            assert created['container']['env'][0]['valueFrom']['secretKeyRef'] == {'name': 'workflow-secret', 'key': 'token'}
            page.get_by_role('heading', name='Prewarming', exact=True).wait_for()
            assert 'Prepared capacity is separate' in page.locator('#content').inner_text()
            page.screenshot(path=str(output / 'template-prewarming.png'), full_page=True, animations='disabled')
            print('collection creation, inline Secrets and prewarming passed', flush=True)

            # Create a persistent Group, then an Agent from the global collection.
            page.goto(base + '/agent-groups?cluster=east')
            page.locator('[data-action=create-group]').click()
            page.locator('#field-name').fill('durable')
            page.locator('#field-namespace').fill('agentrally-durable')
            page.locator('[name=persistentWorkspaces]').check()
            page.locator('#submit').click()
            page.locator('#dialog').wait_for(state='hidden')
            assert fixture.groups['durable']['spec']['persistentWorkspaces'] is True
            fixture.definitions['durable/worker'] = fixture.resource('AgentDefinition', 'worker', {'agentGroupRef': {'name': 'durable'}, 'template': 'generic', 'container': {'image': 'example/worker:v1'}}, 'agentrally-durable')
            page.goto(base + '/instances?cluster=east')
            page.locator('[data-action=create-instance]').click()
            page.locator('#field-scope').select_option('east/durable')
            page.locator('#submit').click()
            page.locator('#settings-name').fill('retained-agent')
            page.locator('#settings-definitionName').select_option('worker')
            page.locator('#settings-workspaceSource').select_option('persistent')
            page.locator('#settings-workspaceSize').fill('3Gi')
            page.locator('#settings-retentionSeconds').fill('0')
            page.locator('#submit').click()
            page.wait_for_url('**/instances/retained-agent')
            retained = fixture.instances['durable/retained-agent']
            assert retained['spec']['workspace']['persistence'] == {'retentionSeconds': 0}
            assert 'Workspace and data are retained' in page.locator('.storage-card').inner_text()
            assert 'no cleanup countdown is active' in page.locator('.storage-card').inner_text()
            assert not page.locator('[data-action=upgrade]').count()
            retained_spec = copy.deepcopy(retained['spec'])
            page.locator('[data-action=edit-instance]').click()
            for name in ('workspaceSource', 'mountPath', 'workspaceSize', 'retentionSeconds', 'revision', 'definitionName'):
                assert page.locator('#settings-' + name).is_disabled(), name
            page.locator('#submit').click()
            page.locator('#dialog').wait_for(state='hidden')
            assert retained_spec == fixture.instances['durable/retained-agent']['spec']
            print('persistent Group and Agent creation and immutability passed', flush=True)

            # Filtering composes with search and keeps Group identity visible.
            fixture.instances['demo/agent']['spec']['operatingMode'] = 'Suspended'
            fixture.observe(fixture.instances['demo/agent'])
            page.goto(base + '/instances?cluster=east')
            page.locator('#agent-status-filter').select_option('Suspended')
            page.wait_for_url('**/instances?cluster=east&status=Suspended')
            expect(page.locator('.instances-card tbody tr')).to_have_count(1)
            page.locator('#agent-group-filter').select_option('east/demo')
            page.locator('#global-search-query').fill('worker')
            page.locator('#global-search').evaluate('(form) => form.requestSubmit()')
            page.wait_for_url('**q=worker')
            assert 'status=Suspended' in page.url and 'group=east%2Fdemo' in page.url
            expect(page.locator('.instances-card tbody tr')).to_have_count(1)
            assert 'demo' in page.locator('.instances-card tbody').inner_text()
            page.goto(base + '/settings')
            page.locator('.tabs a[href="/authentication"]').click()
            page.get_by_role('heading', name='OIDC installation settings').wait_for()
            assert page.locator('#admin-nav [aria-current]').get_attribute('href') == '/settings'
            for path, name in [('/overview', 'overview'), ('/clusters/east/agent-groups/durable', 'group'), ('/clusters/east/agent-groups/durable/instances/retained-agent', 'agent')]:
                page.goto(base + path)
                page.wait_for_function("() => document.querySelector('#content').getAttribute('aria-busy') === 'false'")
                for width in (1440, 390):
                    page.set_viewport_size({'width': width, 'height': 1000})
                    if width == 390:
                        page.wait_for_function('() => document.querySelector("#sidebar").getBoundingClientRect().right <= 1')
                    assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), (path, width)
                    page.screenshot(path=str(output / f'{name}-{width}.png'), full_page=True, animations='disabled')
            assert not errors, errors
            print(json.dumps({'workflowUX': 'passed', 'pageErrors': errors}))
        finally:
            browser.close()


if __name__ == '__main__':
    main()
