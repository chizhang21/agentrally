SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
.PHONY: check check-js browser
check:
	GOWORK=off go test ./...
	GOWORK=off go vet ./...
	$(MAKE) check-js
check-js:
	npm test
	npm run check
	npm run format:check
browser:
	uv run python tests/console_browser.py --chromium "$(CHROMIUM)" --screenshots dist/screenshots
	uv run python tests/access_browser.py --chromium "$(CHROMIUM)" --screenshots dist/screenshots/access
	uv run python tests/workflows_browser.py --chromium "$(CHROMIUM)" --screenshots dist/screenshots/workflows
