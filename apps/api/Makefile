.PHONY: build test lint staticcheck clean tools

# staticcheck version; keep in step with the CI Go job.
STATICCHECK_VERSION ?= 2025.1.1

# Build the API binary
build:
	@mkdir -p bin
	@go build -o bin/api ./cmd/api

# Run all tests
test:
	@go test ./...

# gofmt, go vet (with and without the integration tag) and staticcheck
lint: staticcheck
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed on:"; gofmt -l .; exit 1)
	@go vet ./...
	@go vet -tags integration ./...

# Static analysis (downloads staticcheck through the Go module proxy on first run)
staticcheck:
	@go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...

# Run tests with coverage
test-coverage:
	@go test ./... -coverprofile=coverage.out
	@go tool cover -html=coverage.out

# Clean build artifacts
clean:
	@rm -rf bin/ docs/ coverage.out
	@go clean

# Install development tools (swag for swagger)
tools:
	@go install github.com/swaggo/swag/cmd/swag@v1.16.4
