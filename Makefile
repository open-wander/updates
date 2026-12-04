GOSEC_VERSION := v2.30.0

.PHONY: build test lint check

build:
	go build ./...

test:
	go test ./...

# gosec is run through go run so the version matches CI exactly.
lint:
	go vet ./...
	go run github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION) ./...

check: test lint
