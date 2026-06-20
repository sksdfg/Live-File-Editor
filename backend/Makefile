# backend/Makefile

BINARY_NAME := collab-editor-server
BUILD_DIR   := ./bin
MAIN_PKG    := .
GO          := go
CGO_ENABLED := 1
CC          := gcc

.PHONY: all build deps clean run help check-cc

all: deps build

check-cc:
	@command -v $(CC) >/dev/null 2>&1 || { echo "gcc not found. Install: sudo apt install gcc build-essential"; exit 1; }

deps:
	@echo "→ Fetching Go modules..."
	$(GO) mod tidy
	@echo "  ✓ modules ready"

build: check-cc deps
	@echo "→ Building $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=$(CGO_ENABLED) CC=$(CC) $(GO) build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY_NAME) $(MAIN_PKG)
	@echo "  ✓ Binary → $(BUILD_DIR)/$(BINARY_NAME)"

run: build
	@echo "→ Starting backend on :8080..."
	$(BUILD_DIR)/$(BINARY_NAME)

clean:
	@echo "→ Cleaning build artifacts..."
	@rm -rf $(BUILD_DIR)
	@echo "  ✓ clean"

help:
	@echo ""
	@echo "  Targets:"
	@echo "    make          → deps + build"
	@echo "    make deps     → go mod tidy"
	@echo "    make build    → compile binary to ./bin/ (requires gcc)"
	@echo "    make run      → build then start server"
	@echo "    make clean    → remove ./bin/"
	@echo "    make check-cc → verify gcc is installed"
	@echo ""
