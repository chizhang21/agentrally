"""Real Go console/assets with an API fixture; no Kubernetes lifecycle proof."""
import argparse
import copy
import json
from pathlib import Path
import sys
from playwright.sync_api import sync_playwright
import browser_fixture as fixture
sys.path.insert(0, str(Path(__file__).resolve().parents[2] / 'tests/e2e'))
from processes import console_server


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--chromium', required=True)
    parser.add_argument('--ui-binary', help='Use an existing binary; otherwise build the Go UI')
    parser.add_argument('--screenshots', default=str(fixture.ROOT / 'dist/screenshots'))
    args = parser.parse_args()
    output = Path(args.screenshots)
    output.mkdir(parents=True, exist_ok=True)
    fixture.groups['research'] = fixture.resource('AgentGroup', 'research', {'quota': {'hard': {'count/agentinstances.arally.io': '10'}}})
    fixture.groups['research']['status']['namespace'] = 'agentrally-runtime-rand42'
    fixture.definitions['research/worker'] = fixture.resource('AgentDefinition','worker',{'agentGroupRef':{'name':'research'},'template':'generic','container':{'image':'example/research:v1'}},'agentrally-runtime-rand42')
    fixture.instances['research/agent'] = fixture.resource('AgentInstance','agent',{'agentGroupRef':{'name':'research'},'definitionRef':{'name':'worker'}},'agentrally-runtime-rand42')
    with console_server(args.ui_binary) as base, sync_playwright() as playwright:
        browser = playwright.chromium.launch(headless=True, executable_path=args.chromium, args=['--no-sandbox'])
        try:
            context = browser.new_context(viewport={'width':1440,'height':1000})
            failures = {'group': None}
            def transport(route):
                request = route.request
                from io import BytesIO
                from email.message import Message
                from urllib.parse import urlparse
                path = urlparse(request.url).path
                if failures.get('storage') and path.endswith('/pvcs'):
                    route.fulfill(status=503, json={'error': {'message': 'PVC inventory unavailable'}})
                    return
                if failures.get('oidc') and path == '/v1/auth/config':
                    route.fulfill(json={'registrationEnabled': True, 'oidc': {'displayName': 'Company SSO', 'loginURL': '/v1/auth/oidc/login'}})
                    return
                if failures.get('signedOut') and path == '/v1/auth/me':
                    route.fulfill(status=401, json={'error': {'message': 'Authentication required'}})
                    return
                if failures['group'] and path == '/v1/clusters/east/agent-groups/' + failures['group'] + '/instances':
                    route.fulfill(status=409, content_type='application/json', body=json.dumps({'error': {'message': 'Group inventory unavailable'}}))
                    return
                if path.startswith('/v1/'):
                    handler = object.__new__(fixture.Handler)
                    handler.path = request.url
                    handler.command = request.method
                    handler.headers = Message()
                    for key, value in request.headers.items(): handler.headers[key] = value
                    body = (request.post_data or '').encode()
                    handler.headers['Content-Length'] = str(len(body))
                    handler.rfile = BytesIO(body)
                    handler.send = lambda value, status=200, mime='application/json': route.fulfill(status=status, content_type=mime, body=value if isinstance(value,str) else json.dumps(value))
                    if request.method == 'GET': handler.do_GET()
                    else: handler.mutation()
            context.route(base + '/v1/**', transport)
            # Browser API fixtures must never manufacture page fallback responses.
            for path in ['/clusters/east/events', '/clusters/east/definitions',
                         '/clusters/east/agent-groups/demo/definitions',
                         '/clusters/east/agent-groups/demo/definitions/worker',
                         '/clusters/east/agent-groups/demo/instances/agent']:
                response = context.request.get(base + path)
                assert response.status == 200, (path, response.status)
                assert 'id="platform-nav"' in response.text()
                assert "script-src 'self'" in response.headers['content-security-policy']
            assert context.request.get(base + '/missing.js').status == 404
            page = context.new_page()
            errors = []
            page.on('pageerror', lambda error: errors.append(str(error)))
            page.goto(base + '/clusters/east')
            page.get_by_role('heading', name='East cluster', exact=True).wait_for()
            assert page.locator('#content table').count() == 0, 'Cluster Overview must show a summary instead of resource lists'
            assert page.locator('.cluster-metrics .metric strong').all_text_contents() == ['2', '2', '2', '0']
            assert page.locator('.cluster-overview .state-breakdown').count() == 1
            page.screenshot(path=str(output / 'cluster-overview.png'), full_page=True)
            # Operator idle suspension changes observations, not running intent.
            agent = fixture.instances['research/agent']
            running_status = copy.deepcopy(agent['status'])
            generation = agent['metadata']['generation']
            agent['status']['conditions'] = [
                {'type': 'Ready', 'status': 'False', 'observedGeneration': generation},
                {'type': 'Suspended', 'status': 'True', 'observedGeneration': generation},
            ]
            agent['status']['timings'] = {'suspendedAt': '2026-10-23T00:00:00Z'}
            page.reload()
            page.locator('.cluster-overview').wait_for()
            assert page.locator('.cluster-metrics .metric strong').all_text_contents() == ['2', '2', '1', '1']
            page.goto(base + '/clusters/east/agent-groups/research/instances/agent')
            page.locator('#content .details').first.get_by_text('Suspended', exact=True).wait_for()
            assert 'Resuming' not in page.locator('#content .details').first.inner_text()
            agent['status'] = running_status
            page.goto(base + '/clusters/east')
            page.locator('.cluster-overview').wait_for()
            page.locator('.tabs a[href="/clusters/east/capabilities"]').click()
            page.get_by_role('heading', name='RuntimeClasses', exact=True).wait_for()
            page.get_by_text('kata-qemu', exact=True).wait_for()
            page.get_by_text('csi.example', exact=True).wait_for()
            assert page.locator('#content pre').count() == 0, 'Native inventory JSON must be removed'
            assert 'Discovery conditions' not in page.locator('#content').inner_text()
            page.locator('.tabs a[href="/clusters/east/events"]').click()
            page.locator('.discovery-events-card').wait_for()
            events = page.locator('.discovery-event')
            assert events.count() == 3
            assert 'StorageDiscoveryReady' in events.nth(0).inner_text()
            assert 'Warning' in events.nth(0).inner_text()
            assert 'Unknown' in events.nth(1).inner_text(), 'Stale discovery cannot be Normal'
            assert 'Observed generation 0 / current 1' in events.nth(1).inner_text()
            assert 'not a complete event history' in page.locator('.discovery-events-card').inner_text()
            page.reload()
            page.locator('.discovery-events-card').wait_for()
            assert page.locator('.discovery-event').count() == 3, 'Refresh must replace the snapshot'
            for width in (390, 1440):
                page.set_viewport_size({'width': width, 'height': 1000})
                if width == 390:
                    page.wait_for_function('() => document.querySelector("#sidebar").getBoundingClientRect().right <= 1')
                    page.locator('.tabs a.active').scroll_into_view_if_needed()
                assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), f'Events overflowed at {width}px'
                assert page.locator('.discovery-events-card').evaluate('(node) => node.getBoundingClientRect().right <= innerWidth'), 'Events card must fit the viewport'
                page.screenshot(path=str(output / f'discovery-events-{width}.png'), full_page=True)
            saved_capabilities = fixture.capabilities
            fixture.capabilities = []
            page.reload()
            page.get_by_role('heading', name='No discovery events', exact=True).wait_for()
            fixture.capabilities = saved_capabilities
            page.goto(base + '/clusters/east')
            page.locator('.cluster-overview').wait_for()
            for width in (1024, 768, 390, 1440):
                page.set_viewport_size({'width': width, 'height':1000})
                assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), f'Overview overflowed at {width}px'
                if width == 390:
                    page.wait_for_function('() => document.querySelector("#sidebar").getBoundingClientRect().right <= 1')
                    page.screenshot(path=str(output / 'cluster-overview-mobile.png'), full_page=True)
            failures['group'] = 'research'
            page.reload()
            page.locator('.cluster-overview').wait_for()
            assert page.locator('.cluster-metrics .metric strong').all_text_contents() == ['2', '≥1', '≥1', '—']
            assert 'Partial inventory' in page.locator('.cluster-overview').inner_text()
            assert 'Group inventory unavailable' in page.locator('#content .notice.warn').inner_text()
            failures['group'] = None
            page.reload()
            page.locator('.cluster-overview').wait_for()
            assert page.locator('#platform-nav').get_by_role('link', name='Agent Groups', exact=True).count() == 1, 'AgentGroups need a visible navigation entry'
            navigation = page.locator('#platform-nav a')
            first, second = navigation.nth(0).bounding_box(), navigation.nth(1).bounding_box()
            assert second['y'] >= first['y'] + first['height'], 'Sidebar navigation links must occupy separate rows'
            assert page.locator('#admin-nav a[href="/clusters"]').get_attribute('aria-current') == 'page', 'Cluster pages must mark the platform navigation item'
            page.locator('#nav-toggle').click()
            page.wait_for_function('() => document.getElementById("sidebar").getBoundingClientRect().width === 64')
            assert page.locator('#nav-toggle').get_attribute('aria-expanded') == 'false'
            assert page.locator('#platform-nav .icon-svg').count() == 5
            page.locator('#nav-toggle').click()
            page.wait_for_function('() => document.getElementById("sidebar").getBoundingClientRect().width === 224')
            assert page.locator('#nav-toggle').get_attribute('aria-expanded') == 'true'
            page.locator('#platform-nav a[href="/overview"]').click()
            page.get_by_role('heading', name='Overview', exact=True).wait_for()
            assert page.locator('.overview-metrics .metric strong').all_text_contents() == ['≥2', '≥2', '≥2', '—']
            assert page.locator('#platform-nav a[href="/overview"]').get_attribute('aria-current') == 'page'
            page.locator('#admin-nav a[href="/settings"]').click()
            page.get_by_role('heading', name='Settings', exact=True).first.wait_for()
            assert page.locator('#admin-nav a[href="/settings"]').get_attribute('aria-current') == 'page'
            assert page.locator('#platform-nav [aria-current]').count() == 0
            page.locator('#platform-nav a[href="/agent-groups"]').click()
            page.locator('.agent-groups-card').get_by_role('link', name='research', exact=True).wait_for()
            assert page.locator('#platform-nav a[href="/agent-groups"]').get_attribute('aria-current') == 'page'
            assert 'West cluster' in page.locator('#content .notice.warn').inner_text()
            assert 'Cluster unavailable' in page.locator('#content .notice.warn').inner_text()
            page.locator('.agent-groups-card').get_by_role('link', name='research', exact=True).click()
            page.locator('.group-summary').wait_for()
            assert 'research' in page.locator('.group-summary').inner_text()
            assert 'East cluster' in page.locator('.group-summary').inner_text()
            assert '10' in page.locator('.group-summary').inner_text()
            page.goto(base + '/clusters/east/instances')
            page.locator('.instances-card tbody tr').nth(1).wait_for()
            assert 'Agent Group' in page.locator('.instances-card thead').inner_text()
            assert 'Namespace' not in page.locator('.instances-card thead').inner_text()
            agent_links = page.locator('.instances-card').get_by_role('link', name='agent', exact=True)
            assert agent_links.count() == 2, 'Same-named Agents in different groups must remain distinct'
            assert set(agent_links.evaluate_all('(links) => links.map(link => link.getAttribute("href"))')) == {
                '/clusters/east/agent-groups/demo/instances/agent',
                '/clusters/east/agent-groups/research/instances/agent',
            }
            research_row = page.locator('.instances-card tbody tr').filter(has=page.get_by_role('link', name='research', exact=True))
            assert 'agentrally-runtime-rand42' not in research_row.inner_text()
            page.locator('#global-search input').fill('research')
            page.locator('#global-search').evaluate('(form) => form.requestSubmit()')
            page.wait_for_url('**/clusters/east/instances?q=research')
            page.wait_for_function('() => document.querySelectorAll(".instances-card tbody tr").length === 1')
            page.locator('.instances-card').get_by_role('link', name='agent', exact=True).click()
            page.get_by_role('heading', name='agent', exact=True).wait_for()
            assert page.locator('#content .details').get_by_role('link', name='research', exact=True).get_attribute('href') == '/clusters/east/agent-groups/research'
            assert 'Namespace' not in page.locator('#content .details').first.inner_text()
            page.locator('#content .details').get_by_role('link', name='research', exact=True).click()
            page.locator('.group-summary').wait_for()
            page.screenshot(path=str(output / 'agentgroup-details.png'), full_page=True)
            page.goto(base + '/clusters/east')
            page.get_by_role('heading', name='East cluster', exact=True).wait_for()
            page.locator('.tabs a[href="/clusters/east/agent-groups"]').click()
            page.locator('.tabs a.active[href="/clusters/east/agent-groups"]').wait_for()
            page.locator('.agent-groups-card').get_by_role('link', name='demo', exact=True).click()
            page.locator('.group-summary').wait_for()
            page.get_by_role('link', name='Secrets', exact=True).click()
            page.get_by_role('button', name='Create Secret', exact=True).click()
            page.locator('[name=name]').fill('app-credentials')
            page.locator('[name=key]').fill('token')
            assert page.locator('[name=value]').get_attribute('type') == 'password'
            page.locator('[name=value]').fill('browser-fixture-credential')
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            page.get_by_text('app-credentials', exact=True).wait_for()
            assert 'browser-fixture-credential' not in page.locator('body').inner_text()
            assert page.locator('#fields').inner_html() == '', 'Submitted Secret form must be cleared'
            # Keep escaping coverage in an actual browser instead of a mock DOM.
            worker = fixture.definitions['demo/worker']
            worker['spec']['container']['image'] = '<img src=x onerror="window.__xss=1">'
            page.goto(base + '/clusters/east/agent-groups/demo/definitions/worker')
            page.locator('[data-action=edit-definition]').wait_for()
            assert 'No persistent workspace configured' in page.locator('.storage-card').inner_text()
            assert '<img src=x' in page.locator('#content').inner_text()
            assert page.locator('#content img').count() == 0
            assert page.evaluate('window.__xss') is None
            worker['spec']['container']['image'] = 'example/agent:v1'
            # Create reusable configuration independently of its instances.
            page.goto(base + '/clusters/east/agent-groups/demo/definitions')
            page.locator('[data-action=create-definition]').click()
            assert page.locator('[name=operatingMode]').count() == 0
            page.locator('[name=name]').fill('native-definition')
            page.locator('[name=image]').fill('example/native:v1')
            page.get_by_role('button',name='Add environment variable',exact=True).click()
            page.locator('[data-env-field=name][data-index="0"]').fill('APP_TOKEN')
            page.locator('[data-env-field=source][data-index="0"]').select_option('secret')
            page.locator('[data-env-field=secretName][data-index="0"]').select_option('app-credentials')
            page.locator('[data-env-field=secretKey][data-index="0"]').fill('token')
            page.locator('details').filter(has=page.locator('[name=runtimeClassName]')).locator('summary').first.click()
            page.locator('[name=runtimeClassName]').select_option('kata')
            page.locator('details').filter(has=page.locator('[name=requestCPU]')).locator('summary').first.click()
            page.locator('[name=requestCPU]').fill('250m')
            page.locator('[name=workspaceEnabled]').check()
            page.locator('[name=workspaceSize]').fill('5Gi')
            page.locator('[name=workspaceStorageClass]').select_option('block')
            page.locator('[name=mountPath]').fill('/data/projects')
            assert '/data/projects' in page.locator('.storage-preview').inner_text()
            assert '5Gi' in page.locator('.storage-preview').inner_text()
            assert 'Reuses the existing PVC and its data.' in page.locator('.storage-preview').inner_text()
            page.locator('[name=readOnly]').check()
            assert 'Read only' in page.locator('.storage-preview').inner_text()
            page.locator('[name=readOnly]').uncheck()
            page.locator('#submit').click()
            page.wait_for_url('**/definitions/native-definition')
            definition = fixture.definitions['demo/native-definition']
            assert definition['spec']['container']['image'] == 'example/native:v1'
            assert definition['spec']['container']['env'][0]['valueFrom']['secretKeyRef'] == {'name':'app-credentials','key':'token'}
            assert not {'runtime','operatingMode','lifecycle'} & set(definition['spec'])
            assert '/data/projects' in page.locator('.storage-card').inner_text()
            # Native fields hidden by the form survive exact unchanged roundtrips.
            definition['spec']['container']['envFrom'] = [{'configMapRef':{'name':'advanced'}}]
            definition['spec']['container']['resources']['requests']['example.com/device'] = '2k'
            definition['spec']['container']['readinessProbe'] = {'exec':{'command':['ready']}}
            fixture.observe(definition)
            page.reload()
            page.locator('[data-action=edit-definition]').click()
            page.locator('[name=image]').wait_for()
            original = copy.deepcopy(definition['spec'])
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            assert fixture.definitions['demo/native-definition']['spec'] == original
            page.screenshot(path=str(output/'definition-details.png'),full_page=True)
            # One definition, independently named instances; creating an instance has no image editor.
            page.locator('[data-action=create-instance]').click()
            page.locator('[name=name]').fill('native-agent')
            assert page.locator('[name=image]').count() == 0
            assert page.locator('[name=operatingMode]').count() == 0
            assert page.locator('[name=definitionName]').input_value() == 'native-definition'
            assert '/data/projects' in page.locator('.storage-preview').inner_text(), 'Definition selection must update inherited mount preview'
            assert '5Gi' in page.locator('.storage-preview').inner_text()
            assert page.locator('select[name=revision] option').count() >= 2, 'Published revisions must be selectable without editing a raw hash'
            page.locator('#submit').click()
            page.wait_for_url('**/instances/native-agent')
            instance = fixture.instances['demo/native-agent']
            assert instance['spec']['definitionRef'] == {'name':'native-definition'}
            assert 'container' not in instance['spec'] and 'workspace' not in instance['spec']
            page.locator('#storage-allocation > summary').click()
            page.locator('#content').get_by_text('native-agent-private-pvc',exact=True).wait_for()
            assert '/data/projects' in page.locator('.storage-card').inner_text()
            assert 'Use definition default' in page.locator('.storage-card').inner_text()
            accepted_revision = instance['status']['definition']['revision']
            # Definition edits publish a new revision; the instance remains pinned until an explicit upgrade.
            page.goto(base+'/clusters/east/agent-groups/demo/definitions/native-definition')
            page.locator('[data-action=edit-definition]').click()
            page.locator('[name=image]').fill('example/native:v2')
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            assert fixture.definitions['demo/native-definition']['status']['currentRevision'] != accepted_revision
            page.goto(base+'/clusters/east/agent-groups/demo/instances/native-agent')
            assert 'Configuration unavailable' in page.locator('.storage-card').inner_text()
            assert page.locator('.storage-card').get_by_text('/data/projects', exact=True).count() == 0, 'Never use latest Definition values for an older accepted revision'
            page.locator('#more-actions > summary').click()
            page.locator('[data-action=restart]').wait_for()
            assert fixture.instances['demo/native-agent']['status']['definition']['revision'] == accepted_revision
            page.locator('[data-action=restart]').click()
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            assert fixture.instances['demo/native-agent']['status']['definition']['revision'] == accepted_revision
            page.locator('#more-actions').evaluate('(node) => { node.open = true }')
            page.locator('[data-action=upgrade]').click()
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            assert fixture.instances['demo/native-agent']['status']['definition']['revision'] == fixture.definitions['demo/native-definition']['status']['currentRevision']
            # Instance override changes private PVC defaults without changing the Definition.
            page.locator('[data-action=edit-instance]').click()
            page.locator('[name=workspaceSource]').select_option('private')
            page.locator('[name=workspaceSize]').fill('8Gi')
            page.locator('[name=workspaceStorageClass]').select_option('block')
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            assert fixture.instances['demo/native-agent']['spec']['workspace']['volumeClaimTemplate']['resources']['requests']['storage'] == '8Gi'
            assert fixture.definitions['demo/native-definition']['spec']['workspace']['volumeClaimTemplate']['resources']['requests']['storage'] == '5Gi'
            page.locator('[data-action=suspend]').click()
            page.locator('[data-action=resume]').wait_for()
            assert fixture.instances['demo/native-agent']['spec']['operatingMode'] == 'Suspended'
            before = copy.deepcopy(fixture.instances['demo/native-agent']['spec'])
            page.locator('[data-action=edit-instance]').click()
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            assert fixture.instances['demo/native-agent']['spec'] == before, 'Editing must not resume a suspended instance'
            page.locator('[data-action=resume]').click()
            page.locator('[data-action=suspend]').wait_for()
            # Create-only is not described as a previously paused execution.
            page.goto(base+'/clusters/east/agent-groups/demo/instances')
            page.locator('[data-action=create-instance]').click()
            page.locator('[name=name]').fill('not-started')
            page.locator('[name=definitionName]').select_option('native-definition')
            page.locator('[name=createOnly]').check()
            page.locator('[name=workspaceSource]').select_option('existing')
            page.locator('[name=existingClaimName]').select_option('retained')
            page.locator('[name=mountPath]').fill('/home/agent/data')
            assert '/home/agent/data' in page.locator('.storage-preview').inner_text()
            assert '20Gi' in page.locator('.storage-preview').inner_text()
            assert 'Reuses the existing PVC and its data.' in page.locator('.storage-preview').inner_text()
            page.locator('#submit').click()
            page.wait_for_url('**/instances/not-started')
            page.get_by_role('button',name='Start',exact=True).wait_for()
            assert 'Not started' in page.locator('#content').inner_text()
            assert not fixture.instances['demo/not-started']['status'].get('sandboxName')
            assert page.locator('[data-action=restart]').count() == 0
            page.locator('#storage-allocation > summary').click()
            assert 'No allocation reported' in page.locator('.storage-card').inner_text()
            page.locator('[data-action=resume]').click()
            page.locator('[data-action=suspend]').wait_for()
            assert fixture.instances['demo/not-started']['status']['workspace']['claimName'] == 'retained'
            assert 'Bound' in page.locator('.storage-card').inner_text()
            assert '20Gi' in page.locator('.storage-card').inner_text()
            assert '/home/agent/data' in page.locator('.storage-card').inner_text()
            fixture.instances['demo/not-started']['status']['volumeClaims'] = {'agentrally-workspace': 'retained'}
            page.reload()
            page.locator('#storage-allocation > summary').click()
            page.locator('.storage-card').get_by_text('retained', exact=True).wait_for()
            failures['storage'] = True
            page.reload()
            page.locator('.storage-card').get_by_text('Unable to read PVC details: PVC inventory unavailable', exact=True).wait_for()
            assert '/home/agent/data' in page.locator('.storage-card').inner_text(), 'PVC failures must preserve configuration and Agent actions'
            assert page.locator('[data-action=edit-instance]').count() == 1
            failures['storage'] = False
            page.reload()
            page.locator('#storage-allocation > summary').click()
            page.locator('.storage-card').get_by_text('Bound', exact=True).wait_for()
            page.locator('[data-action=edit-instance]').click()
            assert page.locator('[name=existingClaimName]').input_value() == 'retained'
            page.locator('#cancel-dialog').click()
            page.screenshot(path=str(output/'retained-instance.png'),full_page=True)
            page.locator('#account-trigger').click()
            page.locator('#language-switcher').select_option('zh-CN')
            page.locator('.storage-card').get_by_text('持久化存储', exact=True).wait_for()
            page.wait_for_function('() => !document.getElementById("account-menu").open')
            assert '容器内挂载路径' in page.locator('.storage-card').inner_text()
            assert '复用已有 PVC 及其中的数据。' in page.locator('.storage-card').inner_text()
            page.set_viewport_size({'width':390,'height':844})
            page.wait_for_function('() => document.querySelector("#sidebar").getBoundingClientRect().right <= 1')
            assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), 'Storage card must fit the mobile viewport'
            page.screenshot(path=str(output/'storage-mobile-zh.png'),full_page=True)
            page.locator('[data-action=edit-instance]').click()
            page.locator('[name=mountPath]').fill('/home/agent/data/with/a/very/long/directory/name')
            page.locator('.storage-preview').scroll_into_view_if_needed()
            assert page.locator('.storage-preview').evaluate('(node) => node.getBoundingClientRect().right <= innerWidth'), 'Mount preview must fit a mobile dialog'
            page.screenshot(path=str(output/'storage-preview-mobile-zh.png'),full_page=True)
            page.locator('#cancel-dialog').click()
            page.locator('dialog').wait_for(state='hidden')
            page.locator('#account-trigger').click()
            page.locator('#language-switcher').select_option('en')
            page.locator('.storage-card').get_by_text('Persistent storage', exact=True).wait_for()
            page.wait_for_function('() => !document.getElementById("account-menu").open')
            page.set_viewport_size({'width':1440,'height':1000})
            # External templates belong only to Definitions.
            page.goto(base+'/clusters/east/agent-groups/demo/definitions')
            page.locator('[data-action=create-definition]').click()
            page.locator('[name=name]').fill('external')
            page.locator('[name=template]').select_option('external')
            page.locator('[name=templateRef]').fill('custom-template')
            page.locator('#submit').click()
            page.wait_for_url('**/definitions/external')
            assert fixture.definitions['demo/external']['spec']['templateRef'] == {'name':'custom-template'}
            assert 'container' not in fixture.definitions['demo/external']['spec']
            assert 'Managed by SandboxTemplate' in page.locator('.storage-card').inner_text()
            page.locator('[data-action=edit-definition]').click()
            assert page.locator('[name=template]').is_disabled()
            page.locator('#cancel-dialog').click()
            # Group native policies and quantity syntax remain lossless.
            fixture.groups['demo']['spec'].setdefault('quota',{}).setdefault('hard',{})['count/agentinstances.arally.io']='2k'
            fixture.groups['demo']['spec']['networkPolicy'] = {'podSelector':{},'policyTypes':['Ingress'],'ingress':[]}
            page.goto(base+'/clusters/east/agent-groups/demo')
            page.locator('[data-action=edit-group]').click()
            assert page.locator('[name=quotaAgents]').input_value() == '2k'
            page.locator('[name=podSecurity]').select_option('Baseline')
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            assert fixture.groups['demo']['spec']['quota']['hard']['count/agentinstances.arally.io'] == '2k'
            assert fixture.groups['demo']['spec']['networkPolicy']['ingress'] == []
            page.goto(base+'/clusters/east/events')
            page.locator('.discovery-events-card').wait_for()
            page.locator('#account-trigger').click()
            page.locator('#language-switcher').select_option('zh-CN')
            page.get_by_role('heading',name='能力发现事件',exact=True).wait_for()
            page.locator('#account-trigger').click()
            page.goto(base+'/clusters/east/agent-groups/demo/instances/native-agent')
            page.get_by_role('button',name='编辑 Agent',exact=True).wait_for()
            for width in (390,768,1440):
                page.set_viewport_size({'width':width,'height':1000})
                assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
                page.screenshot(path=str(output/f'instance-{width}.png'),full_page=True)
            # The public client stores only the language preference locally.
            assert page.evaluate('Object.keys(localStorage)') == ['agentrally.console.language']
            failures['oidc'] = True
            failures['signedOut'] = True
            page.goto(base + '/definitions?cluster=east')
            page.locator('.auth-oidc').wait_for()
            assert page.locator('.auth-oidc').get_attribute('href') == '/v1/auth/oidc/login?next=%2Fdefinitions%3Fcluster%3Deast'
            page.goto(base + '/clusters/east/agent-groups/demo')
            page.locator('.auth-oidc').wait_for()
            assert page.locator('.auth-oidc').get_attribute('href') == '/v1/auth/oidc/login?next=%2Fclusters%2Feast%2Fagent-groups%2Fdemo'
            assert page.locator('#auth-form').is_visible()
            for width, height in [(1920, 1080), (390, 844)]:
                page.set_viewport_size({'width': width, 'height': height})
                box = page.locator('.auth-card').bounding_box()
                assert abs(box['x'] + box['width'] / 2 - width / 2) <= 1
                assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
                page.screenshot(path=str(output / f'oidc-login-{width}.png'), full_page=True)
            page.goto(base + '/login?error=oidc')
            page.locator('#auth-error').wait_for(state='visible')
            assert page.locator('#auth-error').inner_text()
            failures['oidc'] = False
            page.goto(base + '/login')
            page.locator('#auth-form').wait_for()
            assert page.locator('.auth-oidc').count() == 0
            assert not errors, errors
            print(json.dumps({'clusterOverviewSummary': 'passed', 'partialOverviewCounts': 'passed', 'agentGroupNavigation': 'passed', 'groupDetails': 'passed', 'clusterAgentGroups': 'passed', 'sameNamedAgents': 'passed', 'groupSearch': 'passed', 'navigation': 'passed', 'overview': 'passed', 'search': 'passed', 'staleConditions': 'passed', 'responsiveInstance': 'passed', 'secretCreation': 'passed', 'environmentVariables': 'passed', 'nativeCreate': 'passed', 'externalTemplate': 'passed', 'generatedNamespace': 'passed', 'explicitRestart': 'passed', 'suspendResume': 'passed', 'replaceDelete': 'passed',
                'references': 'passed', 'structuredAgentEdit': 'passed', 'structuredGroupEdit': 'passed', 'unchangedFormPreservesSpec': 'passed', 'memberRolePrefill': 'passed', 'locale': 'passed', 'mobile': 'passed', 'oidcLogin': 'passed', 'privateWorkspace': 'passed', 'storageMountPreview': 'passed', 'storageRetention': 'passed', 'storageUnknownRevisions': 'passed', 'pvcReadFailureIsolation': 'passed', 'pageErrors': errors}))
        finally:
            browser.close()

if __name__ == '__main__':
    main()
