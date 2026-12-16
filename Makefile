.PHONY: web build-linux test clean

web:
	cd web && npm install --no-audit --no-fund && npm run build

build-linux: web
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/server ./cmd/iptv-server

test:
	go test ./...

clean:
	rm -rf dist internal/webui/dist
