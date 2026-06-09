# frontend/Dockerfile
# ─────────────────────────────────────────────────────────────────────────────
# Multi-stage build.
#
# Stage 1 (builder): Node.js installs deps and builds the Vite production bundle
# Stage 2 (runner):  Nginx serves the static bundle and proxies to backend
#
# The Vite dev proxy (vite.config.js) is NOT used here —
# nginx.conf handles all proxying in the container.
# ─────────────────────────────────────────────────────────────────────────────

# ── Stage 1: build ────────────────────────────────────────────────────────────
FROM node:18-alpine AS builder

WORKDIR /app

# Copy package files first — Docker caches this layer until they change
COPY package.json package-lock.json* ./

# Install all dependencies including devDependencies (needed to build)
# The --frozen-lockfile flag ensures exact versions from package-lock.json
RUN npm install --frozen-lockfile

# Copy the rest of the source
COPY . .

# Build the production bundle into /app/dist
RUN npm run build

# ── Stage 2: serve ────────────────────────────────────────────────────────────
FROM nginx:1.25-alpine

# Remove the default nginx config
RUN rm /etc/nginx/conf.d/default.conf

# Copy our custom nginx config that handles WebSocket + API proxying
COPY nginx.conf /etc/nginx/nginx.conf

# Copy the built Vite output from the builder stage
COPY --from=builder /app/dist /usr/share/nginx/html

# Expose port 80 (nginx default)
EXPOSE 80

CMD ["nginx", "-g", "daemon off;"]
