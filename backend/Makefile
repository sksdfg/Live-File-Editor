# backend/Makefile

BINARY_NAME := collab-editor-server
BUILD_DIR   := ./bin
MAIN_PKG    := .
GO          := go

.PHONY: all build deps clean run help

all: deps build

deps:
	@echo "→ Fetching Go modules..."
	$(GO) mod tidy
	@echo "  ✓ modules ready"

build: deps
	@echo "→ Building $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	$(GO) build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY_NAME) $(MAIN_PKG)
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
	@echo "    make build    → compile binary to ./bin/"
	@echo "    make run      → build then start server"
	@echo "    make clean    → remove ./bin/"
	@echo ""
