GOSEC_VERSION := v2.30.0

.PHONY: build test lint check generate

build:
	go build ./...

test:
	go test ./...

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
