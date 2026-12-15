export GOWORK := off
export GOTOOLCHAIN := go1.26.12
PYTHON ?= python3
.PHONY: proto check-proto test export
proto:
	$(PYTHON) -B tools/generate.py
check-proto:
	$(PYTHON) -B tools/generate.py --check
test: check-proto
	go test -mod=readonly ./...
	$(PYTHON) -B tools/verify.py
export:
	$(PYTHON) -B tools/generate.py --check --export "$(OUT)"
.PHONY: common business openapi
common business openapi:
	$(PYTHON) -B tools/generate.py --surface $@

.PHONY: sdk check-sdk
sdk:
	$(PYTHON) -B tools/generate.py --sdk
check-sdk:
	$(PYTHON) -B tools/generate.py --sdk --check
	go test -mod=readonly -run "^TestSDK" .
	$(PYTHON) -B tools/sdk_verify.py

.PHONY: test-sdk-sync
test-sdk-sync:
	$(PYTHON) -B tools/sdk_flow_test.py

.PHONY: resolve-sdk
resolve-sdk:
	$(PYTHON) -B tools/sdk_resolve.py
