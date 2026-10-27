"""Real console navigation and access forms with an API fixture, not SDK runtime proof."""
import argparse
import copy
from email.message import Message
from io import BytesIO
import json
from pathlib import Path
import sys
from urllib.parse import urlparse
import uuid

from playwright.sync_api import sync_playwright
import browser_fixture as fixture

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / 'tests/e2e'))
from processes import console_server


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--chromium', required=True)
    parser.add_argument('--screenshots', default='dist/screenshots/access')
    args = parser.parse_args()
    output = Path(args.screenshots)
    output.mkdir(parents=True, exist_ok=True)
    settings = {'admin': True, 'oidc': False, 'sdk': True, 'conflict': False, 'holdKey': False}
    principal = {'id': '22222222-2222-4222-8222-222222222222', 'username': 'agent-user', 'platformAdmin': False}
    bindings, keys, writes, paths, held, forbidden = {}, {}, [], [], [], []
    raw_key = 'ae2bk_fixture-only-private-calling-key'
    with console_server() as base, sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=args.chromium, headless=True, args=['--no-sandbox'])
        context = browser.new_context(viewport={'width': 1440, 'height': 1000})

        def transport(route):
            request = route.request
            path = urlparse(request.url).path
            paths.append(path)
            body = json.loads(request.post_data or '{}')
            send = lambda value, status=200: route.fulfill(status=status, json=value)
            if path == '/v1/auth/me':
                return send({'user': {'id': 'fixture-admin', 'username': 'admin', 'platformAdmin': True} if settings['admin'] else principal, 'csrfToken': 'fixture-csrf'})
            if path == '/v1/auth/config':
                return send({'registrationEnabled': False, **({'oidc': {'displayName': 'Company SSO', 'loginURL': '/v1/auth/oidc/login'}} if settings['oidc'] else {})})
            if path == '/v1/platform/config':
                return send({'toolGateway': {'enabled': True, 'publicURL': 'https://tools.example'},
                    'e2b': {'enabled': settings['sdk'], 'publicURL': 'https://sdk.example'},
                    **({'e2bProfiles': ['base-v1', 'base-v2']} if settings['admin'] else {})})
            if path.startswith('/v1/e2b/') or path == '/v1/users':
                if not settings['admin']:
                    forbidden.append(path)
                    return send({'error': {'message': 'Administrator required'}}, 403)
                if path == '/v1/users':
                    return send({'items': [principal, {'id': 'fixture-admin', 'username': 'admin', 'platformAdmin': True}]})
                parts = path.split('/')
                binding = bindings.get(parts[4]) if len(parts) > 4 else None
                if request.method == 'GET':
                    if len(parts) == 4: return send({'items': list(bindings.values())})
                    if len(parts) == 6: return send({'items': list(keys.values())})
                    return send({'binding': binding, 'health': {'native': 'Ready', 'execution': 'Ready'}})
                writes.append((request.method, path, copy.deepcopy(body), request.headers.get('if-match')))
                if len(parts) == 4:
                    assert body['agentGroupUID'] == 'AgentGroup-demo'
                    assert body['principalUserId'] == principal['id']
                    binding = {**body, 'id': str(uuid.uuid4()), 'version': 1, 'state': 'Disabled'}
                    bindings[binding['id']] = binding
                    return send({'binding': binding}, 201)
                if len(parts) >= 6:
                    if request.method == 'DELETE':
                        keys[parts[6]]['revokedAt'] = '2026-10-25T00:00:00Z'
                        return route.fulfill(status=204)
                    key = {'id': str(uuid.uuid4()), 'bindingId': binding['id'], 'name': body['name'], 'prefix': 'ae2bk_fixture', 'version': 1, 'expiresAt': body.get('expiresAt')}
                    keys[key['id']] = key
                    response = {'key': raw_key, 'credential': key}
                    if settings['holdKey']:
                        held.append((route, response))
                        return
                    return send(response, 201)
                if request.method == 'DELETE':
                    assert request.headers['if-match'] == f'"{binding["version"]}"'
                    binding.update(retiredAt='2026-10-25T00:00:00Z', state='Disabled')
                    return route.fulfill(status=204)
                if settings['conflict']:
                    settings['conflict'] = False
                    binding['version'] += 1
                    return send({'error': {'message': 'Binding version changed; refresh before saving'}}, 409)
                assert body['version'] == binding['version']
                binding.update(body)
                binding['version'] += 1
                return send({'binding': binding})
            handler = object.__new__(fixture.Handler)
            handler.path, handler.command, handler.headers = request.url, request.method, Message()
            for key, value in request.headers.items(): handler.headers[key] = value
            data = (request.post_data or '').encode()
            handler.headers['Content-Length'] = str(len(data))
            handler.rfile = BytesIO(data)
            handler.send = lambda value, status=200, mime='application/json': route.fulfill(status=status, content_type=mime, body=value if isinstance(value, str) else json.dumps(value))
            if request.method == 'GET': handler.do_GET()
            else: handler.mutation()

        context.route(base + '/v1/**', transport)
        page = context.new_page()
        errors = []
        page.on('pageerror', lambda e: errors.append(str(e)))
        page.set_default_timeout(15000)
        try:
            page.goto(base + '/definitions')
            page.locator('.definitions-card tbody tr').wait_for()
            assert 'worker' in page.locator('.definitions-card').inner_text()
            assert not any(p.endswith('/instances') for p in paths), 'Templates requested instance inventory'
            assert 'West cluster' in page.locator('#content .notice.warn').inner_text()
            page.locator('#cluster-switcher').select_option('east')
            page.wait_for_url('**/definitions?cluster=east')
            page.locator('.definitions-card tbody tr').wait_for()
            page.locator('#platform-nav a[href="/definitions?cluster=east"][aria-current]').wait_for()
            page.locator('#cluster-switcher').select_option('')
            page.wait_for_url('**/definitions')
            page.goto(base + '/authentication')
            page.get_by_role('heading', name='OIDC installation settings').wait_for()
            assert 'Single sign-on is disabled' in page.locator('#content').inner_text()
            assert 'backend.auth.oidc.existingSecret' in page.locator('#content').inner_text()
            assert page.locator('#admin-nav [aria-current]').get_attribute('href') == '/authentication'
            settings['oidc'] = True
            page.reload()
            page.get_by_text('Company SSO', exact=True).wait_for()
            page.screenshot(path=str(output / 'authentication.png'), full_page=True)
            page.goto(base + '/tool-gateways')
            page.locator('.tool-directory').get_by_role('link', name='Configure tool access').wait_for()
            assert page.locator('#integration-nav [aria-current]').get_attribute('href') == '/tool-gateways'
            page.goto(base + '/sdk-access')
            page.locator('[data-action=sdk-create]').click()
            assert page.locator('textarea').count() == 0
            page.locator('#sdk-name').fill('sdk-demo')
            page.locator('#submit').click()
            page.wait_for_url('**/sdk-access/*')
            page.locator('.sdk-binding-details').wait_for()
            binding = next(iter(bindings.values()))
            assert binding['templateAliases'] == {'base': 'base-v1'}
            assert binding['limits']['maxSandboxes'] == 20
            settings['conflict'] = True
            page.locator('[data-action=sdk-edit]').click()
            page.locator('.sdk-limit-settings summary').click()
            page.locator('#sdk-maxSandboxes').fill('7')
            page.locator('#submit').click()
            page.locator('#form-error').get_by_text('Binding version changed; refresh before saving').wait_for()
            assert binding['limits']['maxSandboxes'] == 20
            page.locator('#cancel-dialog').click()
            page.locator('[data-action=refresh]').click()
            page.wait_for_function('() => !document.querySelector("[data-action=refresh]").disabled')
            page.locator('[data-action=sdk-edit]').click()
            page.locator('.sdk-limit-settings summary').click()
            page.locator('#sdk-maxSandboxes').fill('7')
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            assert binding['limits']['maxSandboxes'] == 7
            for action, expected in [('activate', 'Active'), ('drain', 'Draining'), ('disable', 'Disabled')]:
                page.locator(f'[data-action=sdk-{action}]').click()
                page.locator('#submit').click()
                page.locator('dialog').wait_for(state='hidden')
                assert binding['state'] == expected
            page.locator('[data-action=sdk-issue]').click()
            page.locator('#sdk-name').fill('sdk-caller')
            page.locator('#submit').click()
            page.locator('#sdk-issued-key').wait_for()
            assert page.locator('#sdk-issued-key').input_value() == raw_key
            assert page.evaluate('JSON.stringify(localStorage)') == '{}'
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            page.locator('#sdk-issued-key').wait_for(state='detached')
            assert raw_key not in page.content()
            page.locator('[data-action=sdk-revoke]').click()
            page.locator('#submit').click()
            page.locator('dialog').wait_for(state='hidden')
            assert next(iter(keys.values())).get('revokedAt')
            page.screenshot(path=str(output / 'sdk-binding.png'), full_page=True)
            settings['holdKey'] = True
            page.locator('[data-action=sdk-issue]').click()
            page.locator('#sdk-name').fill('late-response')
            page.locator('#submit').click()
            page.wait_for_function('() => document.getElementById("submit").disabled')
            assert held
            page.evaluate("history.pushState({}, '', '/instances'); window.dispatchEvent(new PopStateEvent('popstate'))")
            page.locator('.instances-card').wait_for()
            page.evaluate("(path) => { history.pushState({}, '', path); window.dispatchEvent(new PopStateEvent('popstate')); }", '/sdk-access/' + binding['id'])
            page.locator('.sdk-binding-details').wait_for()
            held[0][0].fulfill(status=201, json=held[0][1])
            page.wait_for_load_state('networkidle')
            assert not page.locator('#sdk-issued-key').count()
            assert raw_key not in page.content()
            page.goto(base + '/sdk-access/' + binding['id'])
            page.locator('[data-action=sdk-retire]').click()
            page.locator('#submit').click()
            page.wait_for_url('**/sdk-access')
            page.locator('.sdk-bindings').get_by_text('Retired', exact=True).wait_for()
            assert writes[-1][3] is not None
            settings['sdk'] = False
            page.reload()
            page.get_by_text('SDK execution is unavailable', exact=False).wait_for()
            assert not page.locator('[data-action=sdk-create]').count()
            settings['admin'] = False
            page.reload()
            page.get_by_text('SDK execution is unavailable', exact=False).wait_for()
            assert not page.get_by_text('A platform administrator assigns SDK access', exact=False).count()
            settings['sdk'] = True
            page.reload()
            page.get_by_text('A platform administrator assigns SDK access', exact=False).wait_for()
            assert not page.locator('#admin-nav a[href="/users"]').count()
            assert not page.locator('[data-action^=sdk-]').count()
            assert not forbidden
            for path in ('/authentication', '/settings', '/sdk-access'):
                page.goto(base + path)
                page.locator('#content .card').first.wait_for()
                page.set_viewport_size({'width': 390, 'height': 844})
                page.wait_for_function('() => document.documentElement.scrollWidth <= innerWidth')
                page.screenshot(path=str(output / (path[1:] + '-mobile.png')), full_page=True)
            assert not errors, errors
            print(json.dumps({'installationVisibility': 'passed', 'scopedNavigation': 'passed', 'definitionInventory': 'passed',
                'structuredSDKBindings': 'passed', 'versionConflict': 'passed', 'bindingTransitions': 'passed',
                'oneTimeKeyAndNavigationRace': 'passed', 'keyRevocation': 'passed', 'retirementVersion': 'passed',
                'memberAdminBoundary': 'passed', 'responsivePages': 'passed', 'pageErrors': errors}))
        finally:
            browser.close()


if __name__ == '__main__':
    main()
