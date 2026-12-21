all: build
.PHONY: all

# Include the library makefile
include $(addprefix ./vendor/github.com/openshift/build-machinery-go/make/, \
	golang.mk \
	targets/openshift/deps.mk \
)

# Exclude e2e tests from unit testing
GO_TEST_PACKAGES :=./pkg/...
GO_BUILD_FLAGS :=-tags strictfipsruntime,no_openssl
export GOFIPS140=certified

# CGO_ENABLED=0 is scoped to the build target so that go test -race (which
# requires cgo) keeps working during unit/e2e tests.
build: export CGO_ENABLED=0

IMAGE_REGISTRY ?=registry.svc.ci.openshift.org

OPERATOR_VERSION ?= 1.6.0
OPERATOR_SDK_VERSION ?= v1.37.0
# These are targets for pushing images
OPERATOR_IMAGE ?= registry.redhat.io/kueue/kueue-rhel9-operator:latest
BUNDLE_IMAGE ?= mustchange
KUEUE_IMAGE ?= registry.redhat.io/kueue/kueue-rhel9:latest
MUST_GATHER_IMAGE ?= registry.redhat.io/kueue/kueue-must-gather-rhel9:latest

KUBECONFIG ?= ${HOME}/.kube/config

CONTAINER_TOOL ?= podman

CODEGEN_OUTPUT_PACKAGE :=github.com/openshift/kueue-operator/pkg/generated
CODEGEN_API_PACKAGE :=github.com/openshift/kueue-operator/pkg/apis
CODEGEN_GROUPS_VERSION :=kueue:v1

ARTIFACT_DIR ?= reports

## Location to install dependencies to
LOCALBIN ?= $(shell pwd)/bin
$(LOCALBIN):
	mkdir -p $(LOCALBIN)

$(call verify-golang-versions,Dockerfile)

$(call add-crd-gen,kueueoperator,./pkg/apis/kueueoperator/v1,./manifests/,./manifests/)

.PHONY: test-e2e
test-e2e: ginkgo
	${GINKGO} --keep-going --flake-attempts=3 --timeout=90m --label-filter="!disruptive" -v ./test/e2e/...

.PHONY: test-e2e-disruptive
test-e2e-disruptive: ginkgo
	${GINKGO} --keep-going --flake-attempts=3 --timeout=90m --label-filter="disruptive" -v ./test/e2e/...

regen-crd:
	go run ./vendor/sigs.k8s.io/controller-tools/cmd/controller-gen crd paths=./pkg/apis/kueueoperator/v1/... output:crd:dir=./manifests
	cp manifests/kueue.openshift.io_kueues.yaml deploy/crd/kueue-operator.crd.yaml

.PHONY: generate
generate: manifests code-gen generate-clients

.PHONY: manifests
manifests: ## Generate WebhookConfiguration, ClusterRole and CustomResourceDefinition objects.
	go run ./vendor/sigs.k8s.io/controller-tools/cmd/controller-gen crd paths=./pkg/apis/kueueoperator/v1/... output:crd:dir=./manifests

.PHONY: code-gen
code-gen: ## Generate code containing DeepCopy, DeepCopyInto, and DeepCopyObject method implementations.
	go run ./vendor/sigs.k8s.io/controller-tools/cmd/controller-gen object:headerFile="hack/boilerplate.go.txt" paths="./pkg/..."

.PHONY: generate-clients
generate-clients:
	GO=GO111MODULE=on GOTOOLCHAIN=go1.27.0 GOFLAGS=-mod=readonly hack/update-codegen.sh

.PHONY: get-kueue-must-gather-image
get-kueue-must-gather-image:
	@REPO=quay.io/redhat-user-workloads/kueue-operator-tenant/kueue-must-gather-main; \
	MUST_GATHER_COMMIT=$$(for tag in $$(skopeo list-tags docker://$$REPO | jq -r '.Tags[]' | grep -E '^[a-f0-9]{40}$$' | tail -n 10); do \
		created=$$(skopeo inspect docker://$$REPO:$$tag 2>/dev/null | jq -r '.Created'); \
		if [ "$$created" != "null" ] && [ -n "$$created" ]; then echo "$$created $$tag"; fi; \
	done | sort | tail -n1 | awk '{print $$2}'); \
	echo "quay.io/redhat-user-workloads/kueue-operator-tenant/kueue-must-gather-main:$$MUST_GATHER_COMMIT" > .must_gather_image && \
	echo "Using must-gather image with tag: $$MUST_GATHER_COMMIT"

.PHONY: bundle-generate
bundle-generate: operator-sdk regen-crd manifests
	${OPERATOR_SDK} generate bundle --input-dir deploy/ --manifests --version ${OPERATOR_VERSION} 

.PHONY: deploy-ocp
deploy-ocp:
	@KUEUE_IMAGE=$$(cat .kueue_image); \
	hack/update-deploy-files.sh $(OPERATOR_IMAGE) $$KUEUE_IMAGE
	oc apply -f deploy/
	oc apply -f deploy/crd/
	oc apply -f test/e2e/bindata/assets/08_kueue_default.yaml
	hack/revert-deploy-files.sh $(OPERATOR_IMAGE) $$KUEUE_IMAGE
	echo "Waiting for Kueue Controller Manager..."
	timeout 300s bash -c 'until oc get deployment kueue-controller-manager -n openshift-kueue-operator -o jsonpath="{.status.conditions[?(@.type==\"Available\")].status}" | grep -q "True"; do sleep 10; echo "Still waiting..."; done'
	echo "Kueue Controller Manager is ready"

.PHONY: undeploy-ocp
undeploy-ocp:
	hack/undeploy-ocp.sh

.PHONY: deploy-cert-manager
deploy-cert-manager:
	hack/deploy-cert-manager.sh

.PHONY: deploy-upstream-cert-manager
deploy-upstream-cert-manager:
	kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.17.0/cert-manager.yaml

# Below targets require you to login to your registry
.PHONY: operator-build
operator-build:
	${CONTAINER_TOOL} build -f Dockerfile -t ${OPERATOR_IMAGE}

.PHONY: operator-push
operator-push:
	${CONTAINER_TOOL} push ${OPERATOR_IMAGE}

# Below targets require you to login to your registry
.PHONY: bundle-build
bundle-build: bundle-generate
	${CONTAINER_TOOL} build -f bundle.Dockerfile -t ${BUNDLE_IMAGE}

.PHONY: bundle-push
bundle-push:
	${CONTAINER_TOOL} push ${BUNDLE_IMAGE}

.PHONY: fbc-generate
fbc-generate:
	hack/generate-fbc.sh

clean:
	$(RM) ./kueue-operator
	$(RM) -r ./_tmp
.PHONY: clean

.PHONY: lint
lint: golangci-lint ## Run golangci-lint linter 
	$(GOLANGCI_LINT) run --timeout 30m

.PHONY: lint-fix
lint-fix: golangci-lint ## Run golangci-lint linter and perform fixes
	$(GOLANGCI_LINT) run --fix --timeout 30m

.PHONY: lint-api
lint-api: golangci-lint-kal
	export HOME=/tmp; export GOCACHE=/tmp/; export GOLANGCI_LINT_CACHE=/tmp/.cache; $(GOLANGCI_LINT_KAL) run -v --config .golangci-kal.yml

.PHONY: lint-api-fix
lint-api-fix: golangci-lint-kal
	$(GOLANGCI_LINT_KAL) run -v --config .golangci-kal.yml --fix

## Tool Versions
CONTROLLER_TOOLS_VERSION ?= v0.17.1

GOLANGCI_LINT = $(shell pwd)/bin/golangci-lint
GOLANGCI_LINT_VERSION ?= v2.14.0
GOLANGCI_LINT_KAL = $(shell pwd)/bin/golangci-lint-kube-api-linter
golangci-lint:
	@[ -f $(GOLANGCI_LINT) ] || { \
	set -e ;\
	curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b $(shell dirname $(GOLANGCI_LINT)) $(GOLANGCI_LINT_VERSION) ;\
	}

.PHONY: golangci-lint-kal
golangci-lint-kal: golangci-lint ## Build golangci-lint-kal from custom configuration.
	export HOME=/tmp; export GOCACHE=/tmp/; export GOLANGCI_LINT_CACHE=/tmp/.cache; cd hack/golangci-kal && $(GOLANGCI_LINT) custom -v && mv bin/golangci-lint-kube-api-linter ${LOCALBIN}

.PHONY: operator-sdk
OPERATOR_SDK ?= $(LOCALBIN)/operator-sdk
operator-sdk: ## Download operator-sdk locally if necessary.
ifeq (,$(wildcard $(OPERATOR_SDK)))
ifeq (, $(shell which operator-sdk 2>/dev/null))
	@{ \
	set -e ;\
	mkdir -p $(dir $(OPERATOR_SDK)) ;\
	OS=$(shell go env GOOS) && ARCH=$(shell go env GOARCH) && \
	curl -sSLo $(OPERATOR_SDK) https://github.com/operator-framework/operator-sdk/releases/download/$(OPERATOR_SDK_VERSION)/operator-sdk_$${OS}_$${ARCH} ;\
	chmod +x $(OPERATOR_SDK) ;\
	}
else
OPERATOR_SDK = $(shell which operator-sdk)
endif
endif

# Use this target like make sync-manifests VERSION=<version>
.PHONY: sync-manifests
sync-manifests:
	@echo "Syncing manifests in bindata/assets/kueue-operator using a container"
	@podman run --rm \
		-v $(PWD):/workspace:Z \
		-w /workspace \
		python:3.11-slim \
		sh -c " \
			echo 'Checking for Python dependencies...'; \
			pip install pyyaml requests > /dev/null; \
			echo 'Running sync_manifests.py...'; \
			python3 hack/sync_manifests.py $(VERSION) \
		"

# Use this target like make sync-manifests-from-submodule
.PHONY: sync-manifests-from-submodule
sync-manifests-from-submodule:
	hack/sync_manifests.py --src-dir upstream/kueue/src/config/default/

# Extra ginkgo flags, e.g. GINKGO_EXTRA_ARGS="--skip='(?i)jobset|leaderworker'"
GINKGO_EXTRA_ARGS ?=
GINKGO = $(shell pwd)/bin/ginkgo
.PHONY: ginkgo
ginkgo: ## Download ginkgo locally if necessary.
	GOBIN=$(LOCALBIN) GO111MODULE=on go install -mod=mod github.com/onsi/ginkgo/v2/ginkgo@v2.1.4

.PHONY: wait-for-image
wait-for-image:
	@echo "Waiting for operator image $(OPERATOR_IMAGE) to be available..."
	@timeout 10m bash -c 'until skopeo inspect docker://$(OPERATOR_IMAGE) >/dev/null 2>&1; do echo "Operator image not found yet. Retrying in 30s..."; sleep 30; done'
	@echo "Operator image is available."

.PHONY: wait-for-cert-manager
wait-for-cert-manager:
	@echo "Waiting for cert-manager components..."
	@timeout 120s bash -c 'until oc get crd certificates.cert-manager.io >/dev/null 2>&1; do sleep 5; done'
	@echo "cert-manager CRDs installed"
	@timeout 300s bash -c 'until [ "$$(oc get csv -n cert-manager-operator -o jsonpath="{.items[0].status.phase}" 2>/dev/null)" = "Succeeded" ]; do sleep 10; done'
	@echo "cert-manager CSV succeeded"
	@for dep in cert-manager cert-manager-cainjector cert-manager-webhook; do \
		echo "Waiting for $$dep deployment..."; \
		oc wait --for=condition=Available deployment/$$dep -n cert-manager --timeout=300s || exit 1; \
	done

.PHONY: e2e-ci-test
e2e-ci-test: ginkgo
	@echo "Running operator e2e tests..."
	$(GINKGO) --keep-going --flake-attempts=3 --timeout=120m --label-filter="!disruptive && !flaky" $(GINKGO_EXTRA_ARGS) --junit-report=${ARTIFACT_DIR}/e2e-junit.xml --no-color -v ./test/e2e/...

.PHONY: e2e-ci-test-dra
e2e-ci-test-dra: ginkgo
	@echo "Running DRA e2e tests..."
	$(GINKGO) --keep-going --flake-attempts=3 --timeout=90m --label-filter="dra" --junit-report=${ARTIFACT_DIR}/e2e-dra-junit.xml --no-color -v ./test/e2e/...

.PHONY: e2e-ci-test-dra-pd
e2e-ci-test-dra-pd: ginkgo
	@echo "Running DRA Partitionable Devices e2e tests..."
	$(GINKGO) --keep-going --flake-attempts=3 --label-filter="dra-pd" --junit-report=${ARTIFACT_DIR}/e2e-dra-pd-junit.xml --no-color -v ./test/e2e/...

.PHONY: e2e-ci-test-dra-cc
e2e-ci-test-dra-cc: ginkgo
	@echo "Running DRA Consumable Capacity e2e tests..."
	$(GINKGO) --keep-going --flake-attempts=3 --label-filter="dra-consumable-capacity" --junit-report=${ARTIFACT_DIR}/e2e-dra-cc-junit.xml --no-color -v ./test/e2e/...

.PHONY: e2e-ci-test-tas
e2e-ci-test-tas: ginkgo
	@echo "Running TAS e2e tests..."
	$(GINKGO) --keep-going --flake-attempts=3 --label-filter="tas" --junit-report=${ARTIFACT_DIR}/e2e-tas-junit.xml --no-color -v ./test/e2e/...

.PHONY: e2e-ci-test-disruptive
e2e-ci-test-disruptive: ginkgo
	@echo "Running operator e2e tests disuptive..."
	$(GINKGO) --keep-going --flake-attempts=3 --timeout=90m --label-filter="disruptive && !flaky" --junit-report=report.xml --no-color -v ./test/e2e/...

.PHONY: e2e-upstream-test
e2e-upstream-test: ginkgo
	@echo "Running upstream e2e tests..."
	oc apply -f test/e2e/bindata/assets/08_kueue_default.yaml
	@echo "Running e2e tests on OpenShift cluster ($(shell oc whoami --show-server))"
	mkdir -p "$(ARTIFACT_DIR)"
	IMAGE_TAG=$(IMAGE_TAG) GINKGO_ARGS="$(GINKGO_ARGS)" \
	ARTIFACT_DIR=$(ARTIFACT_DIR) E2E_TARGET_FOLDERS="$${E2E_TARGET_FOLDERS:-singlecluster certmanager sequential}" \
	SKIP_DEPLOY=true \
	./upstream/kueue/e2e-test-ocp.sh

.PHONY: install-jobset-operator
install-jobset-operator:
	@echo "Installing Jobset Operator"
	oc create -f hack/manifests/jobset-operator.yaml
	@echo "Waiting for Jobset Operator to be installed"
	@timeout 300s bash -c 'until oc get deployment jobset-operator -n openshift-jobset-operator -o jsonpath="{.status.conditions[?(@.type==\"Available\")].status}" | grep -q "True"; do sleep 10; echo "Still waiting..."; done'
	@echo "Jobset Operator installed"
	@echo "Creating Jobset Instance"
	oc create -f hack/manifests/jobset-operand.yaml
	@echo "Waiting for Jobset Operand to be installed"
	@timeout 300s bash -c 'until oc get deployment jobset-controller-manager -n openshift-jobset-operator -o jsonpath="{.status.conditions[?(@.type==\"Available\")].status}" | grep -q "True"; do sleep 10; echo "Still waiting..."; done'
	@echo "Jobset Operand installed"

.PHONY: install-lws-operator
install-lws-operator:
	@echo "Installing Leader Worker Set Operator"
	oc create -f hack/manifests/lws-operator.yaml
	@echo "Waiting for Leader Worker Set Operator CSV to be succeeded"
	@timeout 300s bash -c 'until oc get deployment openshift-lws-operator -n openshift-lws-operator -o jsonpath="{.status.conditions[?(@.type==\"Available\")].status}" | grep -q "True"; do sleep 10; echo "Still waiting..."; done'
	@echo "Leader Worker Set Operator installed"
	@echo "Creating Leader Worker Set Instance"
	oc create -f hack/manifests/lws-operand.yaml
	@echo "Waiting for Leader Worker Set Operand to be installed"
	@timeout 300s bash -c 'until oc get deployment lws-controller-manager -n openshift-lws-operator -o jsonpath="{.status.conditions[?(@.type==\"Available\")].status}" | grep -q "True"; do sleep 10; echo "Still waiting..."; done'
	@echo "Leader Worker Set Operand installed"

# OLMv1 (ClusterExtension) variants of the targets above.
.PHONY: install-jobset-operator-olmv1
install-jobset-operator-olmv1:
	@echo "Installing Jobset Operator via OLMv1"
	oc apply -f hack/manifests/jobset-operator-olmv1.yaml
	@echo "Waiting for Jobset ClusterExtension to be installed"
	oc wait clusterextension job-set --for=condition=Installed --timeout=300s
	@timeout 300s bash -c 'until oc get deployment jobset-operator -n openshift-jobset-operator -o jsonpath="{.status.conditions[?(@.type==\"Available\")].status}" 2>/dev/null | grep -q "True"; do sleep 10; echo "Still waiting..."; done'
	@echo "Jobset Operator installed"
	@echo "Creating Jobset Instance"
	oc create -f hack/manifests/jobset-operand.yaml
	@echo "Waiting for Jobset Operand to be installed"
	@timeout 300s bash -c 'until oc get deployment jobset-controller-manager -n openshift-jobset-operator -o jsonpath="{.status.conditions[?(@.type==\"Available\")].status}" 2>/dev/null | grep -q "True"; do sleep 10; echo "Still waiting..."; done'
	@echo "Jobset Operand installed"

.PHONY: install-lws-operator-olmv1
install-lws-operator-olmv1:
	@echo "Installing Leader Worker Set Operator via OLMv1"
	oc apply -f hack/manifests/lws-operator-olmv1.yaml
	@echo "Waiting for Leader Worker Set ClusterExtension to be installed"
	oc wait clusterextension leader-worker-set --for=condition=Installed --timeout=300s
	@timeout 300s bash -c 'until oc get deployment openshift-lws-operator -n openshift-lws-operator -o jsonpath="{.status.conditions[?(@.type==\"Available\")].status}" 2>/dev/null | grep -q "True"; do sleep 10; echo "Still waiting..."; done'
	@echo "Leader Worker Set Operator installed"
	@echo "Creating Leader Worker Set Instance"
	oc create -f hack/manifests/lws-operand.yaml
	@echo "Waiting for Leader Worker Set Operand to be installed"
	@timeout 300s bash -c 'until oc get deployment lws-controller-manager -n openshift-lws-operator -o jsonpath="{.status.conditions[?(@.type==\"Available\")].status}" 2>/dev/null | grep -q "True"; do sleep 10; echo "Still waiting..."; done'
	@echo "Leader Worker Set Operand installed"

.PHONY: build-must
build-must:
	$(CONTAINER_TOOL) build -f must-gather/Dockerfile -t $(MUST_GATHER_IMAGE) .

.PHONY: push-must
push-must:
	$(CONTAINER_TOOL) push $(MUST_GATHER_IMAGE)

.PHONY: run-must
# KUEUE_MUST_GATHER_IMAGE is set only by the ART CI flow. Every other caller -
# Konflux-based CI jobs and local usage - leaves it unset and gets the
# previous behavior verbatim.
run-must:
	@if [ -n "$(KUEUE_MUST_GATHER_IMAGE)" ]; then \
	  echo "Using KUEUE_MUST_GATHER_IMAGE=$(KUEUE_MUST_GATHER_IMAGE)"; \
	else \
	  echo "KUEUE_MUST_GATHER_IMAGE not set; resolving the Konflux build"; \
	  $(MAKE) get-kueue-must-gather-image; \
	fi
	@echo "Running must-gather to gather diagnostics..."
	@mkdir -p $${ARTIFACT_DIR:-must-gather}/must-gather
	oc adm must-gather \
	  --image=$(if $(KUEUE_MUST_GATHER_IMAGE),$(KUEUE_MUST_GATHER_IMAGE),$$(cat .must_gather_image)) \
	  --dest-dir=$${ARTIFACT_DIR:-must-gather}/must-gather
	@rm -f .must_gather_image

.PHONY: clean-must
clean-must:
	-$(CONTAINER_TOOL) rmi $(MUST_GATHER_IMAGE) || true

.PHONY: create_operator_namespace
create_operator_namespace:
	oc apply -f deploy/01_namespace.yaml

.PHONY: submodule-update
submodule-update:
	git submodule update --remote

# This workflow just updates the submodule and generates the new manifests
.PHONY: submodule-workflow
submodule-workflow: submodule-update sync-manifests-from-submodule
