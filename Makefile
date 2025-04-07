.PHONY: help build run test fmt lint generate tidy setup

# Default goal when 'make' is run without arguments
.DEFAULT_GOAL := help

BINARY_NAME=agent-browser
CMD_PATH=./cmd/agent-browser
OUTPUT_DIR=out
BINARY_PATH=$(OUTPUT_DIR)/$(BINARY_NAME)

help:
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@echo "  help       Show this help message (default)."
	@echo "  setup      Install required tools (templ, golangci-lint)."
	@echo "  build      Build the Go application binary into $(OUTPUT_DIR)/."
	@echo "  run        Build and run the Go application from $(OUTPUT_DIR)/."
	@echo "  generate   Generate code (e.g., templ files)."
	@echo "  test       Run Go tests."
	@echo "  fmt        Format Go and templ code."
	@echo "  tidy       Tidy Go module files."
	@echo "  lint       Run golangci-lint (requires installation)."

setup:
	@echo "Running setup script..."
	@./scripts/setup.sh

build: generate
	@echo "Building $(BINARY_NAME) into $(OUTPUT_DIR)/..."
	@mkdir -p $(OUTPUT_DIR) # Ensure output directory exists
	@go build -o $(BINARY_PATH) $(CMD_PATH)

run: build
	@echo "Running $(BINARY_NAME) from $(OUTPUT_DIR)/..."
	@$(BINARY_PATH)

generate:
	@echo "Generating templ files..."
	@templ generate

test:
	@echo "Running tests..."
	@go test ./...

fmt: 
	@echo "Formatting code..."
	@templ fmt .
	@gofmt -s -w .

tidy:
	@echo "Tidying modules..."
	@GOPRIVATE=github.com/co-browser/agent-browser go mod tidy

lint:
	@echo "Linting code... (requires golangci-lint)"
	@golangci-lint run
