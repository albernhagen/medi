.PHONY: build test test-coverage test-emulator lint staticcheck clean tools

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

# Run the tests that need the Firestore emulator (docker compose up -d --wait firebase-emulators), as CI
# does. They are the ones named TestEmulator_, and the first command fails on one that isn't; the other
# integration tests call outside services. HTTP calls off this machine go to a closed port, so they fail.
# -count=1 because Go would reuse a pass from before a change to the emulator or firestore.rules.
test-emulator:
	@! grep -rl --include='*_test.go' 'Getenv("FIRESTORE_EMULATOR_HOST")' . | xargs grep -n '^func Test' | grep -v 'func TestEmulator_' \
		|| (echo "name these tests TestEmulator_..., or CI won't run them"; exit 1)
	@FIRESTORE_EMULATOR_HOST=$${FIRESTORE_EMULATOR_HOST:-127.0.0.1:8081} go test -tags integration -count=1 -timeout 2m -run '^TestEmulator_' \
		-exec 'env HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9' \
		$$(grep -rl --include='*_test.go' '^func TestEmulator_' . | xargs -n1 dirname | sort -u)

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

# Install development tools (swag for swagger)
tools:
	@go install github.com/swaggo/swag/cmd/swag@v1.16.4
