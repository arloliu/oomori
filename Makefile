# Use bash so we can rely on pipefail in recipes.
SHELL := /bin/bash

V ?= 0
ifeq ($(V), 1)
override VERBOSE_TAG := -v
endif

TEST_TIMEOUT := 5m
GOLANGCI     ?= golangci-lint
MODULE       := github.com/arloliu/oomori
# The newest release tag; the exp/ tags of measured builds are not releases.
LATEST_TAG   := $(shell git tag -l 'v*' --sort=-v:refname | head -n 1)

.DEFAULT_GOAL := help

.PHONY: help lint fmt vet check test bench ci plans site update-pkg-cache

##@ General

help: ## Print this help
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m [VAR=value ...]\n"} \
		/^[a-zA-Z0-9_.-]+:.*?##/ { printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2 } \
		/^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) }' $(MAKEFILE_LIST)

##@ Lint

lint: ## Run golangci-lint (version pinned in mise.toml)
	@$(GOLANGCI) run

fmt: ## Apply golangci-lint fmt (goimports)
	@$(GOLANGCI) fmt

vet: ## Run go vet
	@go vet ./...

check: lint vet ## Run lint + vet

##@ Test

test: ## Run tests with -short and -race
	@CGO_ENABLED=1 go test ./... -short -race -timeout=$(TEST_TIMEOUT) $(VERBOSE_TAG)

bench: ## Run benchmarks
	@go test ./... -run=^$$ -bench=. -benchmem

##@ CI

ci: check test ## Run check + test

##@ Docs

plans: ## List every plan with its status
	@grep -H '^- Status:' docs/plans/*.md

site: ## Build the user site into site/ (pip install -r requirements-docs.txt first)
	@python3 -m mkdocs build --strict

##@ Release

update-pkg-cache: ## Ask the Go module proxy for the newest release tag, so that pkg.go.dev lists it
	@test -n "$(LATEST_TAG)" || { echo "no release tag"; exit 1; }
	@echo "Fetching $(MODULE)@$(LATEST_TAG) through proxy.golang.org"
	@curl -sSf "https://proxy.golang.org/$(MODULE)/@v/$(LATEST_TAG).info" && echo
