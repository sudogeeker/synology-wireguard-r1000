include build/versions.mk
SHELL := /bin/bash
.DEFAULT_GOAL := build
.DELETE_ON_ERROR:
.NOTPARALLEL:
.PHONY: build test test-linux test-qemu test-e2e lab-kernel package sign-update release clean distclean verify-source

GOFLAGS := -trimpath -buildvcs=false
LDFLAGS := -s -w -buildid= -X main.version=$(HELPER_VERSION)
NATIVE := build/out/wireguard.ko build/out/wg build/out/wg-quick build/out/synowg-app-priv

build: $(NATIVE)
	GOOS=linux GOARCH=amd64 GOAMD64=v1 go build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o build/out/synowg ./tools/synowg
	GOOS=linux GOARCH=amd64 GOAMD64=v1 go build $(GOFLAGS) \
		-ldflags="$(LDFLAGS) -X main.digest=$$(sha256sum build/out/synowg | cut -d' ' -f1)" -o build/out/index.cgi ./tools/dsmcgi

$(NATIVE) &: build/sources.lock scripts/fetch.sh scripts/native.sh kernel/*.patch tools/*.patch tools/synowg-app-priv.c build/versions.mk
	bash scripts/native.sh

verify-source:
	bash scripts/verify-source.sh

test: build
	go test -count=1 ./tools/... ./internal/... ./ui/...
	go vet ./tools/... ./internal/... ./ui/... ./tests/qemu/scgi
	bash tests/check-native.sh
	python3 tests/test_package.py "$(VERSION)"

test-linux: build
	bash tests/linux.sh

lab-kernel: package
	npm ci --prefix tests/browser --ignore-scripts --no-audit --no-fund
	bash tests/qemu/kernel.sh

test-qemu: lab-kernel
	bash tests/qemu/suite.sh

test-e2e: lab-kernel
	bash tests/qemu/suite.sh interop

package: build
	python3 scripts/package.py "$(VERSION)"

sign-update: build
	python3 scripts/release.py "$(VERSION)" --helper-version "$(HELPER_VERSION)" --key "$(SIGNING_KEY)" --sign-update

release: build
	python3 scripts/release.py "$(VERSION)" --helper-version "$(HELPER_VERSION)" --key "$(SIGNING_KEY)"

clean:
	rm -rf build/out build/stage artifacts

distclean: clean
	rm -rf build/cache build/sdk build/work tests/browser/node_modules
