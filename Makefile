SHELL := /bin/bash

.PHONY: help submodules build core helper bundle install test vet fmt static package-linux package-deb clean

help:
	@echo 'make submodules                 initialize core/Clash.Meta'
	@echo 'make build                      build tui/bin/flclash-tui'
	@echo 'make core                       build the privileged core'
	@echo 'make helper                     build the Rust helper with --features tui'
	@echo 'make bundle|install             package or install the three binaries and geo assets'
	@echo 'make test|vet|fmt               run Go checks in tui/'
	@echo 'make static                     cross-build static TUI binaries'
	@echo 'make package-linux|package-deb  build release packages'
	@echo 'make clean                      remove tui/bin and tui/dist'
	@echo 'See tui/README.md and CLAUDE.md.'

submodules:
	git submodule update --init core/Clash.Meta

build core helper bundle install test vet fmt static package-linux package-deb clean:
	$(MAKE) -C tui $@
