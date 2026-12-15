SHELL := bash

GOFILES := $(shell find . -type f -name '*.go' -not -path './.git/*' -not -path './.wip/*' -print)
# Pin the tool invocation for repeatable CI while keeping it out of the
# module's dependency graph. gorelease is a development tool, not a library
# dependency.
GORELEASE_VERSION ?= v0.0.0-20261206190424-7640f1e0f9bf
GORELEASE := go run golang.org/x/exp/cmd/gorelease@$(GORELEASE_VERSION)
GO123_VERSION ?= go1.23.12
RELEASE_BRANCH ?= main

.PHONY: fmt fmt-check lint test test-go123 api check hooks changelog release-notes tag

fmt:
	gofmt -w $(GOFILES)

fmt-check:
	@files="$$(gofmt -l $(GOFILES))"; \
	if [ -n "$$files" ]; then \
		echo "gofmt needed:" >&2; \
		echo "$$files" >&2; \
		exit 1; \
	fi

lint:
	go vet ./...
	shellcheck contrib/check-gofmt contrib/check-commit-msg

test:
	go test ./...

# Validate the oldest supported Go language/toolchain line without making it
# the default development toolchain. Go downloads the pinned toolchain when it
# is not already cached, so this target is exercised in CI rather than as part
# of the normal offline-friendly check target.
test-go123:
	GOTOOLCHAIN=$(GO123_VERSION) go test ./...

# gorelease intentionally requires a clean git worktree. CI checkouts are
# clean, so they always run the API check. A dirty local development checkout
# gets an explicit skip rather than a misleading failure; run it again after
# committing or stashing. Before the first semver tag there is no API baseline,
# so -base=none validates the current module without failing for lack of a tag.
api:
	@status="$$(git status --porcelain 2>/dev/null || echo __not_a_git_repo__)"; \
	if [ "$$status" = "__not_a_git_repo__" ]; then \
		echo "gorelease skipped: not a git worktree"; \
	elif [ -n "$$status" ]; then \
		echo "gorelease skipped: dirty worktree (gorelease requires a clean repo)"; \
	else \
		describe_at=HEAD; \
		if git describe --exact-match --tags --match 'v[0-9]*' HEAD >/dev/null 2>&1; then \
			describe_at=HEAD^; \
		fi; \
		if base="$$(git describe --tags --match 'v[0-9]*' --abbrev=0 "$$describe_at" 2>/dev/null)"; then \
			echo "gorelease base $$base"; \
			$(GORELEASE) -base="$$base"; \
		else \
			echo "gorelease base none (first release)"; \
			$(GORELEASE) -base=none; \
		fi; \
	fi

check: fmt-check lint test api

# Both stages explicitly: installing only the default pre-commit stage would
# leave the configured conventional-commit commit-msg hook inactive.
hooks:
	pre-commit install --hook-type pre-commit --hook-type commit-msg

changelog:
	mkdir -p dist
	git-cliff --output dist/CHANGELOG.md

# TAG may name an existing tag (CI after a tag push) or one about to be cut
# (a local dry run). Probe the ref because those need different git-cliff
# selections.
release-notes:
	@test -n "$(TAG)" || { echo "error: TAG is required, e.g. make release-notes TAG=v0.0.0" >&2; exit 1; }
	@mkdir -p dist
	@if git rev-parse -q --verify "refs/tags/$(TAG)" >/dev/null; then \
		git-cliff --current --strip header --output dist/RELEASE_NOTES.md; \
	else \
		git-cliff --unreleased --tag "$(TAG)" --strip header --output dist/RELEASE_NOTES.md; \
	fi

# Guarded annotated-tag creation for a source-only Go module. This target is
# deliberately conservative: clean tree, release branch, no existing tag, full
# check, and a gorelease validation of the exact proposed version. It does not
# push; pushing the reviewed tag remains a separate explicit act.
tag:
	@test -n "$(TAG)" || { echo "error: TAG is required, e.g. make tag TAG=v0.0.0" >&2; exit 1; }
	@echo "$(TAG)" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$$' || { echo "error: TAG must be full semver vX.Y.Z" >&2; exit 1; }
	@branch="$$(git branch --show-current)"; \
	test "$$branch" = "$(RELEASE_BRANCH)" || { echo "error: tags are created on $(RELEASE_BRANCH), not $$branch" >&2; exit 1; }
	@test -z "$$(git status --porcelain)" || { echo "error: worktree must be clean" >&2; exit 1; }
	@! git rev-parse -q --verify "refs/tags/$(TAG)" >/dev/null || { echo "error: tag $(TAG) already exists" >&2; exit 1; }
	$(MAKE) check
	@if base="$$(git describe --tags --match 'v[0-9]*' --abbrev=0 2>/dev/null)"; then \
		$(GORELEASE) -base="$$base" -version="$(TAG)"; \
	else \
		$(GORELEASE) -base=none -version="$(TAG)"; \
	fi
	git tag -a "$(TAG)" -m "$(TAG)"
	@echo "created $(TAG); review it, then push explicitly with: git push origin $(TAG)"
