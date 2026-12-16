FROM node:20-bookworm-slim AS web
WORKDIR /app/web
COPY web/package.json ./
RUN npm install --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26-bookworm AS go
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /app/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /server ./cmd/iptv-server

FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg ca-certificates tzdata && rm -rf /var/lib/apt/lists/*
WORKDIR /home/ZhuoQu/IPTV
COPY --from=go /server /home/ZhuoQu/IPTV/server
VOLUME ["/home/ZhuoQu/IPTV/data", "/home/ZhuoQu/IPTV/cache", "/home/ZhuoQu/IPTV/ffmpeg"]
EXPOSE 443 5678/tcp 5678/udp
ENTRYPOINT ["/home/ZhuoQu/IPTV/server", "-db", "/home/ZhuoQu/IPTV/data/iptv.db", "-data", "/home/ZhuoQu/IPTV/cache", "-ffdir", "/home/ZhuoQu/IPTV/ffmpeg", "-tls-dir", "/home/ZhuoQu/IPTV/data/tls", "-admin", ":443"]
