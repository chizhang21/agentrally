SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
GO_MODULES := api orchestrator ui
ifneq ($(strip $(AGENTRALLY_OPERATOR_DIR)),)
override AGENTRALLY_OPERATOR_DIR := $(abspath $(AGENTRALLY_OPERATOR_DIR))
export AGENTRALLY_OPERATOR_DIR
endif
VERSION := $(shell sed -n 's/^appVersion: "\(.*\)"/\1/p' charts/agentrally/Chart.yaml)
.PHONY: check test vet ui-check charts generated build chart-package images dev-images push-images e2e e2e-kind browser contract sync-operator-schemas security licenses release-artifacts auth-test e2b-contract e2b-test tool-gateway-test
check: fmt-check test vet ui-check charts generated

.PHONY: fmt-check
fmt-check:
	bash scripts/check-go-format.sh

test:
	@for module in $(GO_MODULES); do (cd $$module && GOWORK=off go test -timeout 120s ./...); done
vet:
	@for module in $(GO_MODULES); do (cd $$module && GOWORK=off go vet ./...); done
ui-check:
	$(MAKE) -C ui check-js
auth-test:
	bash scripts/test-auth.sh
e2b-contract:
	bash scripts/test-e2b-contract.sh
e2b-test:
	bash scripts/test-e2b.sh
e2e-kind:
	bash scripts/test-native-kind.sh
tool-gateway-test:
	bash scripts/test-tool-gateway.sh
charts:
	helm lint charts/agentrally
	helm template agentrally charts/agentrally -n agentrally-system >/dev/null
	helm lint charts/agentrally --set backend.podSecurityContext.runAsUser=null,backend.podSecurityContext.fsGroup=null,ui.web.route.enabled=true
	helm template agentrally charts/agentrally -n agentrally-system --set backend.podSecurityContext.runAsUser=null,backend.podSecurityContext.fsGroup=null,ui.web.route.enabled=true >/dev/null
	helm template agentrally charts/agentrally -n agentrally-system --set ui.enabled=false >/dev/null
	helm template agentrally charts/agentrally --set toolGateway.enabled=true --set toolGateway.publicURL=https://tools.example >/dev/null
	helm template agentrally charts/agentrally --set toolGateway.enabled=true --set toolGateway.publicURL=https://tools.example --set toolGateway.web.route.enabled=true >/dev/null

generated:
	@task_spec=$$(mktemp); trap 'rm -f "$$task_spec"' EXIT; go run ./api/cmd/openapi > "$$task_spec"; cmp api/openapi.json "$$task_spec"
build:
	mkdir -p dist/bin
	rm -f dist/bin/*-execution-gateway
	CGO_ENABLED=0 go build -trimpath -o dist/bin/agentrally-orchestrator ./orchestrator/cmd/orchestrator
	CGO_ENABLED=0 go build -trimpath -o dist/bin/agentrally-ui ./ui/cmd/ui
	CGO_ENABLED=0 go build -trimpath -o dist/bin/agentrally-envd ./orchestrator/cmd/envd
chart-package:
	mkdir -p dist/charts
	rm -f dist/charts/*execution-gateway-*.tgz
	helm package charts/agentrally --destination dist/charts
images:
	bash scripts/images.sh build
dev-images:
	AGENTRALLY_IMAGE_TAG=dev bash scripts/images.sh build
push-images:
	bash scripts/images.sh push

e2e:
	bash scripts/test-api.sh
browser:
	$(MAKE) -C ui browser CHROMIUM="$(CHROMIUM)"

contract:
	@test -n "$(AGENTRALLY_OPERATOR_DIR)" || { echo "Set AGENTRALLY_OPERATOR_DIR to the native operator checkout"; exit 2; }
	AGENTRALLY_OPERATOR_DIR="$(abspath $(AGENTRALLY_OPERATOR_DIR))" go test ./orchestrator/internal/httpapi -run TestNativeSchemaMatchesOperator -count=1
sync-operator-schemas:
	@test -n "$(AGENTRALLY_OPERATOR_DIR)" || { echo "Set AGENTRALLY_OPERATOR_DIR to the native operator checkout"; exit 2; }
	go run ./orchestrator/cmd/operator-schemas "$(AGENTRALLY_OPERATOR_DIR)"
	@task_spec=$$(mktemp); trap 'rm -f "$$task_spec"' EXIT; go run ./api/cmd/openapi > "$$task_spec"; chmod 644 "$$task_spec"; mv "$$task_spec" api/openapi.json
security:
	@for module in $(GO_MODULES); do (cd $$module && GOWORK=off govulncheck ./...); done
	gitleaks git . --redact=100
licenses:
	bash scripts/licenses.sh
release-artifacts:
	bash scripts/release-artifacts.sh
