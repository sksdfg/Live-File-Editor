#!/usr/bin/env bash
# start.sh
# One command to build the Go backend and start both servers.
#
#   start-file-app              → build + start backend and frontend
#   start-file-app --backend    → backend only
#   start-file-app --frontend   → frontend only
#   start-file-app --clean      → wipe build artefacts and logs

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
BOLD='\033[1m'
RESET='\033[0m'

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BACKEND_DIR="$SCRIPT_DIR/backend"
FRONTEND_DIR="$SCRIPT_DIR/frontend"
BINARY="$BACKEND_DIR/bin/collab-editor-server"
LOG_DIR="$SCRIPT_DIR/logs"

BACKEND_PID=""
FRONTEND_PID=""

log()  { echo -e "${BOLD}${BLUE}[start-file-app]${RESET} $*"; }
ok()   { echo -e "  ${BOLD}${GREEN}✓${RESET} $*"; }
warn() { echo -e "  ${BOLD}${YELLOW}⚠${RESET} $*"; }
fail() {
    echo -e "  ${BOLD}${RED}✗ ERROR:${RESET} $*"
    exit 1
}

cleanup() {
    echo ""
    log "Shutting down..."
    if [[ -n "$BACKEND_PID" ]] && kill -0 "$BACKEND_PID" 2>/dev/null; then
        kill "$BACKEND_PID" 2>/dev/null
        ok "Backend stopped  (pid $BACKEND_PID)"
    fi
    if [[ -n "$FRONTEND_PID" ]] && kill -0 "$FRONTEND_PID" 2>/dev/null; then
        kill "$FRONTEND_PID" 2>/dev/null
        ok "Frontend stopped (pid $FRONTEND_PID)"
    fi
    log "Done. Goodbye."
    exit 0
}
trap cleanup SIGINT SIGTERM

print_banner() {
    echo -e "${CYAN}${BOLD}"
    echo "  ╔═══════════════════════════════════════╗"
    echo "  ║       collab-editor  start script     ║"
    echo "  ║  Go backend  +  Vite frontend (dev)   ║"
    echo "  ╚═══════════════════════════════════════╝"
    echo -e "${RESET}"
}

port_in_use() {
    ss -tlnp 2>/dev/null | grep -q ":$1 " ||
    lsof -iTCP:"$1" -sTCP:LISTEN -t >/dev/null 2>&1
}

# ─────────────────────────────────────────────────────────────────────────────
# STEP 1 — check dependencies
# ─────────────────────────────────────────────────────────────────────────────
check_deps() {
    log "Step 1/4 — Checking system dependencies..."
    local missing=0

    if ! command -v go &>/dev/null; then
        warn "go not found.   Fix: sudo apt install golang-go"
        missing=1
    else
        ok "go    $(go version | awk '{print $3}')"
    fi

    if ! command -v npm &>/dev/null; then
        warn "npm not found.  Fix: sudo apt install nodejs npm"
        missing=1
    else
        ok "npm   $(npm --version)"
    fi

    if ! command -v gcc &>/dev/null; then
        warn "gcc not found.  Fix: sudo apt install gcc build-essential"
        missing=1
    else
        ok "gcc   $(gcc --version | head -1 | grep -oP '\d+\.\d+\.\d+' | head -1)"
    fi

    if ! command -v make &>/dev/null; then
        warn "make not found. Fix: sudo apt install make"
        missing=1
    else
        ok "make  $(make --version | head -1 | grep -oP '\d+\.\d+' | head -1)"
    fi

    if [[ $missing -eq 1 ]]; then
        fail "Install the missing tools above then re-run start-file-app."
    fi

    ok "All dependencies present."
}

# ─────────────────────────────────────────────────────────────────────────────
# STEP 2 — build backend
# ─────────────────────────────────────────────────────────────────────────────
build_backend() {
    log "Step 2/4 — Building Go backend..."

    if [[ ! -d "$BACKEND_DIR" ]]; then
        fail "Backend directory not found: $BACKEND_DIR"
    fi

    if [[ ! -f "$BACKEND_DIR/Makefile" ]]; then
        fail "Makefile not found in $BACKEND_DIR"
    fi

    if [[ ! -f "$BACKEND_DIR/main.go" ]]; then
        fail "main.go not found in $BACKEND_DIR"
    fi

    log "  Running make build..."
    if ! make -C "$BACKEND_DIR" build; then
        fail "make build failed — see errors above."
    fi

    if [[ ! -f "$BINARY" ]]; then
        fail "Binary not produced at $BINARY"
    fi

    ok "Backend binary ready → $BINARY"
}

# ─────────────────────────────────────────────────────────────────────────────
# STEP 3 — setup frontend
# ─────────────────────────────────────────────────────────────────────────────
setup_frontend() {
    log "Step 3/4 — Setting up frontend..."

    if [[ ! -d "$FRONTEND_DIR" ]]; then
        fail "Frontend directory not found: $FRONTEND_DIR"
    fi

    # Detect Windows node_modules in WSL — missing Linux rollup binary
    local rollup_linux="$FRONTEND_DIR/node_modules/@rollup/rollup-linux-x64-gnu"
    local needs_install=0

    if [[ ! -d "$FRONTEND_DIR/node_modules" ]]; then
        log "  node_modules not found — will install."
        needs_install=1
    elif [[ ! -d "$rollup_linux" ]]; then
        warn "node_modules missing Linux native binaries (likely installed on Windows)."
        warn "Removing and reinstalling inside WSL..."
        rm -rf "$FRONTEND_DIR/node_modules" "$FRONTEND_DIR/package-lock.json"
        needs_install=1
    else
        ok "node_modules valid (skipping install)."
    fi

    if [[ $needs_install -eq 1 ]]; then
        log "  Running npm install..."
        if ! npm install --prefix "$FRONTEND_DIR"; then
            fail "npm install failed — see errors above."
        fi
        if [[ ! -d "$rollup_linux" ]]; then
            fail "Rollup Linux binary still missing after npm install."
        fi
        ok "npm install complete."
    fi
}

# ─────────────────────────────────────────────────────────────────────────────
# STEP 4 — start servers
# ─────────────────────────────────────────────────────────────────────────────
start_backend() {
    if port_in_use 8080; then
        warn "Port 8080 already in use — skipping backend start."
        warn "Kill it with:  sudo lsof -ti:8080 | xargs kill -9"
        return
    fi

    mkdir -p "$LOG_DIR"

    "$BINARY" 2>&1 | tee "$LOG_DIR/backend.log" &
    BACKEND_PID=$!

    local waited=0
    while ! port_in_use 8080 && [[ $waited -lt 8 ]]; do
        sleep 0.5
        waited=$((waited + 1))
    done

    if kill -0 "$BACKEND_PID" 2>/dev/null; then
        ok "Backend  running  pid=$BACKEND_PID  →  http://localhost:8080"
        ok "Backend  log      →  $LOG_DIR/backend.log"
    else
        fail "Backend crashed on startup. Check: $LOG_DIR/backend.log"
    fi
}

start_frontend() {
    if port_in_use 5173; then
        warn "Port 5173 already in use — skipping frontend start."
        warn "Kill it with:  sudo lsof -ti:5173 | xargs kill -9"
        return
    fi

    mkdir -p "$LOG_DIR"

    npm run dev --prefix "$FRONTEND_DIR" 2>&1 | tee "$LOG_DIR/frontend.log" &
    FRONTEND_PID=$!

    local waited=0
    while ! port_in_use 5173 && [[ $waited -lt 12 ]]; do
        sleep 0.5
        waited=$((waited + 1))
    done

    if kill -0 "$FRONTEND_PID" 2>/dev/null; then
        ok "Frontend running  pid=$FRONTEND_PID  →  http://localhost:5173"
        ok "Frontend log      →  $LOG_DIR/frontend.log"
    else
        fail "Frontend crashed on startup. Check: $LOG_DIR/frontend.log"
    fi
}

# ─────────────────────────────────────────────────────────────────────────────
# CLEAN
# ─────────────────────────────────────────────────────────────────────────────
do_clean() {
    log "Cleaning all build artefacts..."
    [[ -f "$BACKEND_DIR/Makefile" ]] && make -C "$BACKEND_DIR" clean
    rm -rf "$FRONTEND_DIR/node_modules" "$FRONTEND_DIR/package-lock.json"
    rm -rf "$LOG_DIR"
    ok "Clean complete. Run start-file-app to rebuild from scratch."
    exit 0
}

# ─────────────────────────────────────────────────────────────────────────────
# MAIN
# ─────────────────────────────────────────────────────────────────────────────
main() {
    print_banner

    case "${1:-both}" in

        --clean)
            do_clean
            ;;

        --backend)
            check_deps
            build_backend
            log "Step 4/4 — Starting backend only..."
            start_backend
            echo ""
            echo -e "${BOLD}${GREEN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${RESET}"
            echo -e "  Backend  →  ${CYAN}http://localhost:8080${RESET}"
            echo -e "  Log      →  ${CYAN}$LOG_DIR/backend.log${RESET}"
            echo -e "${BOLD}${GREEN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${RESET}"
            echo -e "  Press ${BOLD}Ctrl+C${RESET} to stop."
            echo ""
            wait "$BACKEND_PID"
            ;;

        --frontend)
            check_deps
            setup_frontend
            log "Step 4/4 — Starting frontend only..."
            start_frontend
            echo ""
            echo -e "${BOLD}${GREEN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${RESET}"
            echo -e "  Frontend  →  ${CYAN}http://localhost:5173${RESET}"
            echo -e "  Log       →  ${CYAN}$LOG_DIR/frontend.log${RESET}"
            echo -e "${BOLD}${GREEN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${RESET}"
            echo -e "  Press ${BOLD}Ctrl+C${RESET} to stop."
            echo ""
            wait "$FRONTEND_PID"
            ;;

        both|"")
            check_deps
            build_backend
            setup_frontend
            log "Step 4/4 — Starting both servers..."
            start_backend
            start_frontend
            echo ""
            echo -e "${BOLD}${GREEN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${RESET}"
            echo -e "${BOLD}  Everything is running!${RESET}"
            echo -e ""
            echo -e "  App   →  ${CYAN}http://localhost:5173${RESET}"
            echo -e "  API   →  ${CYAN}http://localhost:8080${RESET}"
            echo -e "  Logs  →  ${CYAN}$LOG_DIR/${RESET}"
            echo -e "${BOLD}${GREEN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${RESET}"
            echo -e "  Press ${BOLD}Ctrl+C${RESET} to stop both servers."
            echo ""
            wait -n "$BACKEND_PID" "$FRONTEND_PID" 2>/dev/null || true
            cleanup
            ;;

        *)
            echo "Usage: start-file-app [--backend | --frontend | --clean]"
            exit 1
            ;;
    esac
}

main "$@"
