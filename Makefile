.PHONY: help build run test fmt lint generate tidy all

# Default goal when 'make' is run without arguments
.DEFAULT_GOAL := help

BINARY_NAME=agent-browser
CMD_PATH=./cmd/agent-browser

help:
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@echo "  help       Show this help message (default)."
	@echo "  build      Build the Go application binary."
	@echo "  run        Build and run the Go application."
	@echo "  generate   Generate code (e.g., templ files)."
	@echo "  test       Run Go tests."
	@echo "  fmt        Format Go and templ code."
	@echo "  lint       Run golangci-lint (requires installation)."
	@echo "  tidy       Tidy Go module files."

build: generate
	@echo "Building $(BINARY_NAME)..."
	@go build -o $(BINARY_NAME) $(CMD_PATH)/main.go

run: build
	@echo "Running $(BINARY_NAME)..."
	@./$(BINARY_NAME)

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
	@go mod tidy

lint:
	@echo "Linting code... (requires golangci-lint)"
	@golangci-lint run 