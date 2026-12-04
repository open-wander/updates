GOSEC_VERSION := v2.30.0

.PHONY: build test lint check generate run image

build:
	go build ./...

# -race needs cgo; the concurrent reload test is only meaningful with it.
test:
	go test -race ./...

# gosec is run through go run so the version matches CI exactly.
lint:
	go vet ./...
	go run github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION) ./...

check: test lint

# Calls the GitHub API and rewrites v1/. Not part of check. The generate
# workflow normally does this; set GITHUB_TOKEN to avoid the unauthenticated
# rate limit.
generate:
	go run ./cmd/generate

# Serves the saved fixtures on :8080 for local poking. Not product data.
run:
	go run ./cmd/updates -source-dir internal/service/testdata -db $$(mktemp -d)/updates.db

# Builds the container image locally. Not part of check.
image:
	docker build --build-arg VERSION=dev -t updates:dev .
