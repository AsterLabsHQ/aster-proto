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
