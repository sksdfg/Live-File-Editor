# Collab Editor

A real-time collaborative text editor with pessimistic locking, lock queues, and instant synchronization across multiple users.

## Features

- **Pessimistic Locking** — lines must be locked before editing to prevent conflicts
- **Lock Queue System** — users can queue for locked lines; promoted when the lock is released
- **Real-time Sync** — WebSocket-based instant updates to all connected users
- **File Upload** — upload `.txt`, `.go`, `.js`, `.py`, `.md`, `.c`, `.cpp`, `.java`, `.ts`, `.jsx`, `.rs` files
- **User Presence** — see who is online and who is editing what
- **Lock Notifications** — get notified when promoted from queue to lock holder
- **Keyboard Shortcuts** — navigate and edit without touching the mouse

---

## Keyboard Shortcuts

Most shortcuts use **Ctrl** (or **Cmd** on Mac). Navigate between lines using **Arrow Up / Down**.

| Shortcut | Action | Description |
|---|---|---|
| **↑ / ↓ Arrow** | Navigate | Move between lines (no mouse needed) |
| **Ctrl + E** | Expand | Toggle action buttons for the focused line |
| **Ctrl + L** | Lock | Lock the focused line for editing |
| **Ctrl + A** | Add Line | Insert a new line after the focused line |
| **Ctrl + R** | Remove Line | Delete the focused line (if not locked) |
| **Ctrl + I** | Invite | Show user presence / invite panel |
| **Ctrl + Q** | Queue | Join the queue for the focused line |
| **Ctrl + U** | Unlock | Save changes and release the lock |
| **Ctrl + S** | Save | Save changes to the current line |
| **Shift + S** | Save | Save changes to the focused line (no Ctrl required) |
| **Esc** | Cancel | Cancel editing and release lock |

**Keyboard-only workflow:**

```
↓              navigate to next line
Ctrl+E         expand action buttons
Ctrl+L         lock the line
<type>         edit content
Shift+S        save
Ctrl+U         unlock and move on
Ctrl+Q         queue for a line locked by someone else
```

---

## Running the Application

There are three ways to start the app. Pick one.

---

### Option 1 — One command (recommended, Linux / WSL)

Install the alias once:

```bash
chmod +x setup-alias.sh
./setup-alias.sh
source ~/.bashrc
```

Then every time:

```bash
start-file-app
```

That single command:
1. Checks `go`, `npm`, `make` are installed
2. Builds the Go binary via `make build`
3. Detects and fixes any Windows/WSL `node_modules` mismatch automatically
4. Starts the backend on `:8080` and the Vite dev server on `:5173`

Other modes:

```bash
start-file-app --backend    # Go server only
start-file-app --frontend   # Vite dev server only
start-file-app --clean      # wipe bin/ and node_modules
```

Logs are written to `logs/backend.log` and `logs/frontend.log`.

---

### Option 2 — Manual (Linux / WSL / Mac)

**Terminal 1 — backend:**

```bash
cd backend
go run main.go
```

Server starts on `http://localhost:8080`.

**Terminal 2 — frontend:**

```bash
cd frontend
npm install
npm run dev
```

Dev server starts on `http://localhost:5173`.

---

### Option 3 — Docker (Windows, Mac, or Linux)

Requires [Docker Desktop](https://www.docker.com/products/docker-desktop/). No Go, Node, or gcc needed on the host.

**Project layout expected by Docker:**

```
collab-editor/
├── docker-compose.yml
├── backend/
│   └── Dockerfile
└── frontend/
    ├── Dockerfile
    └── nginx.conf
```

**Build and start both containers (PowerShell or CMD on Windows):**

```powershell
docker compose up --build
```

**Run in the background:**

```powershell
docker compose up --build -d
```

**Stop everything:**

```powershell
docker compose down
```

| Service | URL |
|---|---|
| App (frontend) | `http://localhost:3000` |
| Backend API | `http://localhost:8080` |
| Health check | `http://localhost:8080/health` |

**Other useful Docker commands:**

```powershell
# View running containers
docker compose ps

# Tail live logs
docker compose logs -f
docker compose logs -f backend
docker compose logs -f frontend

# Rebuild one service after a code change
docker compose up --build backend

# Wipe everything including images and volumes
docker compose down --rmi all --volumes
```

---

## Architecture

### Backend (Go)

```
backend/
├── main.go                    entry point, starts server and hub
├── Makefile                   build targets (make build, make clean)
├── Dockerfile                 multi-stage Go build → Alpine runtime
├── go.mod
├── hub/hub.go                 WebSocket client registry and broadcaster
├── handlers/handlers.go       HTTP and WebSocket event handlers
├── filemanager/filemanager.go file state, locking, queue management
└── models/models.go           data structures (File, Line, QueueEntry, events)
```

### Frontend (React + Vite)

```
frontend/
├── Dockerfile                 Vite build → Nginx static server
├── nginx.conf                 proxies /ws and REST endpoints to backend
├── vite.config.js             dev proxy (used in local dev only)
└── src/
    ├── App.jsx                root component, login and editor screens
    ├── components/
    │   ├── LineEditor.jsx     single line with edit area and action buttons
    │   ├── UserPresence.jsx   active users display and invite panel
    │   ├── TagPanel.jsx       file snapshots / tag browser
    │   └── LockNotification.jsx  popup when promoted from queue
    ├── hooks/
    │   └── useWebSocket.js    central state management via WebSocket events
    └── services/
        └── websocket.js       WebSocket wrapper with typed message helpers
```

---

## Events Flow

```
User locks line     → LOCK_LINE      → server grants or queues
Server promotes     → LINE_LOCKED    → client shows notification
User edits          → local state only (no network until save)
User unlocks        → UNLOCK_LINE    → server broadcasts LINE_UPDATED
All clients         receive LINE_UPDATED and re-render
```

---

## Logging

Backend logs are written to `backend/LOGS/logger.txt` and include:

- user joins and leaves
- lock acquisitions and releases
- queue promotions
- file uploads
- errors

When running via Docker: `docker compose logs -f backend`

When running via `start-file-app`: `tail -f logs/backend.log`

---

## Building for Production

**Backend — compile to binary:**

```bash
cd backend
make build
# binary at backend/bin/collab-editor-server
```

**Frontend — build optimized bundle:**

```bash
cd frontend
npm run build
# output in frontend/dist/
```

**Docker — build images without running:**

```powershell
docker build -t collab-editor-backend ./backend
docker build -t collab-editor-frontend ./frontend
```

---

## Environment Requirements

| Tool | Version | Required for |
|---|---|---|
| Go | 1.21+ | backend (local dev) |
| Node.js | 18+ | frontend (local dev) |
| npm | 9+ | frontend (local dev) |
| make | any | local build shortcut |
| Docker Desktop | any | containerized run |

---

## Troubleshooting

**WebSocket connection fails**
- Check the backend is running on port 8080
- In local dev, check `frontend/vite.config.js` proxy points to `ws://localhost:8080`
- In Docker, nginx handles the proxy — check `frontend/nginx.conf`

**`@rollup/rollup-linux-x64-gnu` error on WSL**
- `node_modules` was installed on Windows. The `start-file-app` script fixes this automatically.
- Manual fix: `rm -rf frontend/node_modules frontend/package-lock.json && npm install --prefix frontend`

**File upload fails**
- Supported formats: `.txt`, `.go`, `.js`, `.py`, `.md`, `.c`, `.cpp`, `.java`, `.ts`, `.jsx`, `.rs`
- Check the backend `/upload` endpoint is reachable

**Locks not syncing**
- Refresh the page to reconnect
- Check the browser console for WebSocket errors
- Check backend logs: `backend/LOGS/logger.txt` or `docker compose logs -f backend`

**Port already in use**
```bash
# Linux / WSL
sudo lsof -ti:8080 | xargs kill -9
sudo lsof -ti:5173 | xargs kill -9

# Windows (PowerShell)
netstat -ano | findstr :8080
taskkill /PID <pid> /F
```

**Docker build fails on Windows**
- Ensure Docker Desktop is running (whale icon in system tray)
- Run `docker compose down --rmi all` then `docker compose up --build` to start clean

---

## License

MIT
