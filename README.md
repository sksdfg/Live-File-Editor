# Live File Editor

A real-time collaborative file editing platform built with Go, React.js, and WebSockets. The system allows multiple users to work on the same file simultaneously while preventing editing conflicts through a line-level locking mechanism.

## Features

* Real-time file synchronization using WebSockets
* Multi-user collaborative editing
* Line-level locking and unlocking
* Conflict prevention during concurrent edits
* Event-driven communication between clients and server
* Low-latency update broadcasting
* Session management for connected users
* Concurrent backend processing using Go goroutines and mutexes

## Architecture

### Frontend

* React.js
* Vite
* WebSocket Client

### Backend

* Go
* Gorilla WebSocket
* Goroutines
* Mutexes
* Event Broadcasting System

## How It Works

1. Users connect to the server through WebSockets.
2. The server maintains active user sessions.
3. When a user locks a line:

   * The lock ownership is stored by the server.
   * Other users cannot modify that line.
4. When a user edits a locked line:

   * The change is sent as a WebSocket event.
   * The server validates ownership.
   * The update is broadcast to all connected clients.
5. When editing is complete:

   * The user unlocks the line.
   * Other users can now acquire the lock.

This approach prevents simultaneous modifications to the same line while allowing collaboration on different sections of the file.

## Project Structure

collab-editor/

├── backend/

│   ├── main.go

│   ├── go.mod

│   └── ...

│

└── frontend/

```
├── src/

├── package.json

└── ...
```

## Setup Instructions

### Backend

Open Terminal 1:

```bash
cd collab-editor/backend

go mod tidy

go run main.go
```

The backend server starts on:

```text
http://localhost:8080
```

### Frontend

Open Terminal 2:

```bash
cd collab-editor/frontend

npm install

npm run dev
```

The frontend starts on:

```text
http://localhost:5173
```

WebSocket requests are automatically proxied to:

```text
ws://localhost:8080/ws
```

## Example Workflow

1. User A opens the file.
2. User B opens the same file.
3. User A locks Line 10.
4. User B sees Line 10 as locked.
5. User A edits Line 10.
6. Changes are broadcast instantly.
7. User A unlocks Line 10.
8. User B can now acquire the lock and edit.

## Technologies Used

* Go
* Gorilla WebSocket
* React.js
* Vite
* JavaScript
* WebSockets

## Learning Outcomes

This project demonstrates:

* Real-time communication
* Event-driven architecture
* Concurrent programming in Go
* WebSocket-based systems
* Synchronization using mutexes
* Distributed collaboration concepts
* State management across multiple clients
* Conflict resolution strategies
