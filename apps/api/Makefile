.PHONY: build test test-coverage lint staticcheck clean tools

# staticcheck version, pinned so local runs and CI agree.
STATICCHECK_VERSION := 2026.2.2

# Build the API binary
build:
	@mkdir -p bin
	@go build -o bin/api ./cmd/api

# Run all tests
test:
	@go test ./...

# Run tests with coverage
test-coverage:
	@go test ./... -coverprofile=coverage.out
	@go tool cover -html=coverage.out

# Run staticcheck, without and with the integration tag (downloads the pinned version on first run)
staticcheck:
	@go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...
	@go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) -tags integration ./...

# Every static check CI runs: gofmt, go vet and staticcheck, each also on integration-tagged files
lint:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed on:"; gofmt -l .; exit 1)
	@go vet ./...
	@go vet -tags integration ./...
	@$(MAKE) --no-print-directory staticcheck

# Clean build artifacts
clean:
	@rm -rf bin/ docs/ coverage.out
	@go clean

# Install development tools (swag for swagger), at the library version in go.mod
tools:
	@go install github.com/swaggo/swag/cmd/swag@$$(go list -m -f '{{.Version}}' github.com/swaggo/swag)
