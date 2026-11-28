# IXP Manager (Go) — build helper.
#
#   make build    compile the SPA and embed it into the Go binary (bin/ixpm)
#   make go       compile the Go binary only (uses the SPA already in web/dist)
#   make web      build the SPA only
#   make test     go vet + go test (set IXPM_TEST_DSN to include DB-backed tests)
#   make parity   diff the API v4 responses against the PHP app (containers required)

VERSION ?= 7.4.1
export IXPM_VERSION := $(VERSION)

.PHONY: build go web test vet parity clean

build: web go

web:
	cd web && npm ci --silent 2>/dev/null || npm install --silent
	cd web && npm run build

go:
	go build -ldflags="-s -w" -o bin/ixpm ./cmd/ixpm

vet:
	go vet ./...

test: vet
	go test ./...

parity:
	python3 -I tools/apicmp.py

clean:
	rm -rf bin web/dist
