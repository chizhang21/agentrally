SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
VERSION := $(shell sed -n 's/^appVersion: "\(.*\)"/\1/p' ../charts/agentrally/Chart.yaml)
IMAGE ?= agentrally-ui:$(VERSION)
.PHONY: check check-js image browser
check:
	GOWORK=off go test ./...
	GOWORK=off go vet ./...
	$(MAKE) check-js
check-js:
	npm test
	npm run check
	npm run format:check
image:
	docker build -f ui/Containerfile -t $(IMAGE) ..
browser:
	uv run python tests/console_browser.py --chromium "$(CHROMIUM)" --screenshots dist/screenshots
	uv run python tests/access_browser.py --chromium "$(CHROMIUM)" --screenshots dist/screenshots/access
	uv run python tests/workflows_browser.py --chromium "$(CHROMIUM)" --screenshots dist/screenshots/workflows
