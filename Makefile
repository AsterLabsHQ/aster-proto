export GOWORK := off
export GOTOOLCHAIN := go1.26.12
export GOPRIVATE := github.com/AsterLabsHQ/aster-proto
export GONOPROXY := $(GOPRIVATE)
export GONOSUMDB := $(GOPRIVATE)
PYTHON ?= python3
.PHONY: proto check-proto test export
proto:
	$(PYTHON) -B tools/generate.py
check-proto:
	$(PYTHON) -B tools/generate.py --check
test: check-proto
	go test -mod=readonly ./...
export:
	$(PYTHON) -B tools/generate.py --check --export "$(OUT)"
.PHONY: business openapi
business openapi:
	$(PYTHON) -B tools/generate.py --surface $@
