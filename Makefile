# Nexus Framework - developer entry points.
# Full stack provisioning (k3s, stack, certs) is nexus-installer's job, not this file.

SHELL := /bin/bash
.DEFAULT_GOAL := help

PREFIX ?= $(HOME)/.local
BINDIR := $(PREFIX)/bin
DESTDIR ?=

GO_MODULES := nexus-engine nexus-cli nexus-installer

.PHONY: help build build-engine build-cli build-installer build-agent test test-go test-agent vet fmt fmt-go fmt-agent check install uninstall release clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-14s %s\n", $$1, $$2}'

# --- Build -------------------------------------------------------------------
build: build-engine build-cli build-installer build-agent ## Build all four components

build-engine: ## Build nexus-engine -> nexus-engine/nexus-engine
	cd nexus-engine && go build -o nexus-engine ./cmd

build-cli: ## Build nexus-cli -> nexus-cli/nexus
	cd nexus-cli && go build -o nexus .

build-installer: ## Build nexus-installer -> nexus-installer/nexus-installer
	cd nexus-installer && go build -o nexus-installer .

build-agent: ## Build nexus-node-agent -> nexus-node-agent/target/release/nexus-node-agent
	cd nexus-node-agent && cargo build --release

# --- Test / check -----------------------------------------------------------
test: test-go test-agent ## Run all tests

test-go: ## go test across the three Go modules
	@set -e; for m in $(GO_MODULES); do echo "== $$m"; (cd $$m && go test ./...); done

test-agent: ## cargo test for the node agent
	cd nexus-node-agent && cargo test

vet: ## go vet across the three Go modules
	@set -e; for m in $(GO_MODULES); do echo "== $$m"; (cd $$m && go vet ./...); done

fmt: fmt-go fmt-agent ## Format Go and Rust sources

fmt-go:
	gofmt -w nexus-engine nexus-cli nexus-installer

fmt-agent:
	cd nexus-node-agent && cargo fmt

check: vet test ## vet + test (no file writes)

# --- Install (binaries only, user-local by default) --------------------------
install: build ## Install the four binaries into $(BINDIR)
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 0755 nexus-engine/nexus-engine "$(DESTDIR)$(BINDIR)/nexus-engine"
	install -m 0755 nexus-cli/nexus "$(DESTDIR)$(BINDIR)/nexus"
	install -m 0755 nexus-installer/nexus-installer "$(DESTDIR)$(BINDIR)/nexus-installer"
	install -m 0755 nexus-node-agent/target/release/nexus-node-agent "$(DESTDIR)$(BINDIR)/nexus-node-agent"

uninstall: ## Remove the four binaries from $(BINDIR)
	rm -f "$(DESTDIR)$(BINDIR)/nexus-engine" "$(DESTDIR)$(BINDIR)/nexus" "$(DESTDIR)$(BINDIR)/nexus-installer" "$(DESTDIR)$(BINDIR)/nexus-node-agent"

# --- Release -----------------------------------------------------------------
release: ## Dry-run the signed release pipeline (ship); ARGS='--dry-run=false --confirm' publishes
	ship release $(ARGS)

clean: ## Remove build artifacts
	rm -f nexus-engine/nexus-engine nexus-cli/nexus nexus-installer/nexus-installer
	cd nexus-node-agent && cargo clean
