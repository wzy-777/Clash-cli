SHELL := /bin/bash

GO ?= go
CARGO ?= cargo
VERSION ?= 0.1.0

BIN_DIR := bin
DIST_DIR := dist
BUNDLE_DIR := $(DIST_DIR)/bundle
PREFIX ?= /usr
BINDIR ?= $(PREFIX)/bin
LIBDIR ?= $(PREFIX)/lib/flclash-tui
STATIC_TARGETS ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

.PHONY: build core helper bundle install test vet fmt static package-linux package-deb clean

build:
	mkdir -p $(BIN_DIR)
	$(GO) build -ldflags "-X main.version=$(VERSION)" -o $(BIN_DIR)/flclash-tui ./cmd/flclash-tui
	ln -sfn ../../assets $(BIN_DIR)/assets

core:
	mkdir -p $(BIN_DIR)
	cd ../core && CGO_ENABLED=0 $(GO) build -trimpath -ldflags '-s -w' -o ../tui/$(BIN_DIR)/flclash-tui-core ./cmd/core
	chmod 0755 $(BIN_DIR)/flclash-tui-core

helper: core
	cd ../services/helper && \
		CORE_SHA256="$$(sha256sum ../../tui/$(BIN_DIR)/flclash-tui-core | cut -d' ' -f1)" \
		CORE_NAME=flclash-tui-core \
		$(CARGO) build --release --locked --features tui
	cp ../services/helper/target/release/helper $(BIN_DIR)/flclash-tui-helper
	chmod 0755 $(BIN_DIR)/flclash-tui-helper

bundle: build helper
	rm -rf $(BUNDLE_DIR)
	mkdir -p $(BUNDLE_DIR)
	cp $(BIN_DIR)/flclash-tui $(BIN_DIR)/flclash-tui-core $(BIN_DIR)/flclash-tui-helper $(BUNDLE_DIR)/
	cp -R ../assets $(BUNDLE_DIR)/assets

install: bundle
	install -d -m 0755 $(DESTDIR)$(BINDIR) $(DESTDIR)$(LIBDIR)
	install -m 0755 $(BUNDLE_DIR)/flclash-tui $(DESTDIR)$(BINDIR)/flclash-tui
	install -m 0755 $(BUNDLE_DIR)/flclash-tui-core $(DESTDIR)$(LIBDIR)/flclash-tui-core
	install -m 0755 $(BUNDLE_DIR)/flclash-tui-helper $(DESTDIR)$(LIBDIR)/flclash-tui-helper
	install -d -m 0755 $(DESTDIR)$(LIBDIR)/assets/data
	install -m 0644 $(BUNDLE_DIR)/assets/data/* $(DESTDIR)$(LIBDIR)/assets/data/

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

static:
	VERSION=$(VERSION) OUT_DIR=$(DIST_DIR) ./scripts/build-static.sh $(STATIC_TARGETS)

package-linux: bundle
	VERSION=$(VERSION) ./scripts/package-linux.sh linux/amd64

package-deb: bundle
	VERSION=$(VERSION) ./scripts/package-deb.sh

clean:
	rm -rf $(BIN_DIR) $(DIST_DIR)
