SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
GO_MODULES := api orchestrator ui
AGENTRALLY_E2E_RUNTIME_IMAGE ?= agentrally-envd:dev
ifneq ($(strip $(AGENTRALLY_OPERATOR_DIR)),)
override AGENTRALLY_OPERATOR_DIR := $(abspath $(AGENTRALLY_OPERATOR_DIR))
export AGENTRALLY_OPERATOR_DIR
endif
.PHONY: check help fmt-check test vet ui-check check-chart check-generated build chart-package images dev-images push-images test-runtime-image test-api e2e-kind test-ui check-operator-contract sync-operator-schemas security licenses release-artifacts auth-test e2b-contract e2b-test tool-gateway-test
check: fmt-check test vet ui-check check-chart check-generated ## Run local source, UI, chart and generated-file checks.

help: ## List available targets.
	@awk -F ':[^#]*## ' '/^[a-z][a-z0-9-]*:.*## / { printf "  %-24s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

fmt-check: ## Check Go formatting.
	bash scripts/check-go-format.sh

test: ## Run Go tests in every module.
	@for module in $(GO_MODULES); do (cd $$module && GOWORK=off go test -timeout 120s ./...); done
vet: ## Run go vet in every module.
	@for module in $(GO_MODULES); do (cd $$module && GOWORK=off go vet ./...); done
ui-check: ## Check browser JavaScript syntax, formatting and unit tests.
	$(MAKE) -C ui check-js
auth-test: ## Test authentication, Connector enrollment and restore on SQLite and PostgreSQL.
	bash scripts/test-auth.sh
e2b-contract: ## Check pinned experimental E2B SDK protocols.
	bash scripts/test-e2b-contract.sh
e2b-test: ## Run experimental E2B race and PostgreSQL tests.
	bash scripts/test-e2b.sh
e2e-kind: ## Exercise Orchestrator and Operator in disposable Kubernetes.
	bash scripts/test-native-kind.sh
tool-gateway-test: ## Test the real MCP tool gateway integration.
	bash scripts/test-tool-gateway.sh
check-chart: ## Lint and render supported Helm configurations.
	helm lint charts/agentrally
	helm lint charts/agentrally -f examples/values/ephemeral.yaml
	helm lint charts/agentrally -f examples/values/postgresql.yaml
	helm template agentrally charts/agentrally -n agentrally-system >/dev/null
	helm lint charts/agentrally --set backend.podSecurityContext.runAsUser=null,backend.podSecurityContext.fsGroup=null,ui.web.route.enabled=true
	helm template agentrally charts/agentrally -n agentrally-system --set backend.podSecurityContext.runAsUser=null,backend.podSecurityContext.fsGroup=null,ui.web.route.enabled=true >/dev/null
	helm template agentrally charts/agentrally -n agentrally-system --set ui.enabled=false >/dev/null
	helm template agentrally charts/agentrally --set toolGateway.enabled=true --set toolGateway.publicURL=https://tools.example >/dev/null
	helm template agentrally charts/agentrally --set toolGateway.enabled=true --set toolGateway.publicURL=https://tools.example --set toolGateway.web.route.enabled=true >/dev/null

check-generated: ## Compare committed OpenAPI against generated output.
	@task_spec=$$(mktemp); trap 'rm -f "$$task_spec"' EXIT; go run ./api/cmd/openapi > "$$task_spec"; cmp api/openapi.json "$$task_spec"
build: ## Build platform binaries.
	rm -rf dist/bin
	mkdir -p dist/bin
	CGO_ENABLED=0 go build -trimpath -o dist/bin/agentrally-orchestrator ./orchestrator/cmd/orchestrator
	CGO_ENABLED=0 go build -trimpath -o dist/bin/agentrally-ui ./ui/cmd/ui
chart-package: ## Package the platform Helm chart.
	rm -rf dist/charts
	mkdir -p dist/charts
	helm package charts/agentrally --destination dist/charts
images: ## Build the Orchestrator and UI images.
	bash scripts/images.sh build
dev-images: ## Build platform images with the stable dev tag.
	AGENTRALLY_IMAGE_TAG=dev bash scripts/images.sh build
push-images: ## Push the platform images to the configured registry.
	bash scripts/images.sh push
test-runtime-image: ## Build the envd image used by native test fixtures.
	docker build -f orchestrator/Containerfile.envd -t "$(AGENTRALLY_E2E_RUNTIME_IMAGE)" .

test-api: ## Exercise the local Orchestrator and UI APIs.
	bash scripts/test-api.sh
test-ui: ## Run the browser workflow suites.
	$(MAKE) -C ui browser CHROMIUM="$(CHROMIUM)"

check-operator-contract: ## Compare schemas with the selected Operator checkout.
	@test -n "$(AGENTRALLY_OPERATOR_DIR)" || { echo "Set AGENTRALLY_OPERATOR_DIR to the native operator checkout"; exit 2; }
	AGENTRALLY_OPERATOR_DIR="$(abspath $(AGENTRALLY_OPERATOR_DIR))" go test ./orchestrator/internal/httpapi -run TestNativeSchemaMatchesOperator -count=1
sync-operator-schemas: ## Update Operator CRD snapshots and OpenAPI.
	@test -n "$(AGENTRALLY_OPERATOR_DIR)" || { echo "Set AGENTRALLY_OPERATOR_DIR to the native operator checkout"; exit 2; }
	go run ./orchestrator/cmd/operator-schemas "$(AGENTRALLY_OPERATOR_DIR)"
	@task_spec=$$(mktemp); trap 'rm -f "$$task_spec"' EXIT; go run ./api/cmd/openapi > "$$task_spec"; chmod 644 "$$task_spec"; mv "$$task_spec" api/openapi.json
security: ## Run vulnerability and secret scans.
	@for module in $(GO_MODULES); do (cd $$module && GOWORK=off govulncheck ./...); done
	gitleaks git . --redact=100
licenses: ## Generate third-party dependency attribution.
	bash scripts/licenses.sh
release-artifacts: ## Package binaries, chart, licenses and checksums.
	bash scripts/release-artifacts.sh
