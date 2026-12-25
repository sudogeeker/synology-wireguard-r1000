include build/versions.mk
SHELL := /bin/bash
.DEFAULT_GOAL := build
.DELETE_ON_ERROR:
.NOTPARALLEL:
.PHONY: build test test-linux test-qemu package release clean distclean verify-source

GOFLAGS := -trimpath -buildvcs=false
LDFLAGS := -s -w -buildid= -X main.version=$(VERSION)
NATIVE := build/out/wireguard.ko build/out/wg build/out/wg-quick

build: $(NATIVE)
	GOOS=linux GOARCH=amd64 GOAMD64=v1 go build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o build/out/synowg ./tools/synowg
	GOOS=linux GOARCH=amd64 GOAMD64=v1 go build $(GOFLAGS) \
		-ldflags="$(LDFLAGS) -X main.digest=$$(sha256sum build/out/synowg | cut -d' ' -f1)" -o build/out/index.cgi ./tools/dsmcgi

$(NATIVE) &: build/sources.lock scripts/fetch.sh scripts/native.sh kernel/*.patch tools/*.patch build/versions.mk
	bash scripts/native.sh

verify-source:
	bash scripts/verify-source.sh

test: build
	go test -count=1 ./tools/... ./internal/... ./ui/...
	go vet ./tools/... ./internal/... ./ui/...
	bash tests/check-native.sh
	python3 tests/test_package.py "$(VERSION)"

test-linux: build
	bash tests/linux.sh

test-qemu: package
	npm ci --prefix tests/browser --ignore-scripts --no-audit --no-fund
	bash tests/qemu/kernel.sh
	bash tests/qemu/suite.sh

package: build
	python3 scripts/package.py "$(VERSION)"

release: build
	python3 scripts/release.py "$(VERSION)" --key "$(SIGNING_KEY)"

clean:
	rm -rf build/out build/stage artifacts

distclean: clean
	rm -rf build/cache build/sdk build/work tests/browser/node_modules
