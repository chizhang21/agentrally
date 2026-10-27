"""Read-only smoke check of a deployed native console with an existing login cookie."""
import argparse
import json
from playwright.sync_api import sync_playwright


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--url', required=True)
    parser.add_argument('--chromium')
    parser.add_argument('--storage-state', required=True)
    args = parser.parse_args()
    base = args.url.rstrip('/')
    with sync_playwright() as playwright:
        launch = {'headless': True, 'args': ['--no-sandbox']}
        if args.chromium:
            launch['executable_path'] = args.chromium
        browser = playwright.chromium.launch(**launch)
        try:
            context = browser.new_context(storage_state=args.storage_state)
            writes, errors = [], []
            page = context.new_page()
            page.on('request', lambda req: writes.append(req.url) if req.method not in ('GET', 'HEAD') else None)
            page.on('pageerror', lambda err: errors.append(str(err)))
            page.goto(base + '/clusters')
            page.locator('#content table').wait_for()
            result = page.evaluate('fetch("/v1/clusters").then(r => r.json())')
            for cluster in result['items']:
                if cluster['connectionState'] != 'Online':
                    continue
                page.goto(base + '/clusters/' + cluster['id'] + '/capabilities')
                page.locator('#content').get_attribute('aria-busy')
                page.wait_for_function('() => document.querySelector("#content").getAttribute("aria-busy") === "false"')
            assert not writes, writes
            assert not errors, errors
            print(json.dumps({'clusters': len(result['items']), 'pageErrors': errors, 'writes': writes}))
        finally:
            browser.close()

if __name__ == '__main__':
    main()
