.PHONY: dev build clean

dev:
	@echo "Starting Go server on :9595..."
	go run . serve --port 9595

dev-web:
	@echo "Starting Vite dev server on :5173..."
	cd web && npm run dev

build-web:
	cd web && npm install --legacy-peer-deps --cache /tmp/npm-cache && npm run build

build-server:
	$(eval VERSION := $(shell node -p "require('./web/package.json').version" 2>/dev/null || echo "dev"))
	CGO_ENABLED=1 go build \
		-ldflags "-X github.com/prasenjeet-symon/minicode/internal/version.Version=$(VERSION) \
		          -X github.com/prasenjeet-symon/minicode/internal/cli.version=$(VERSION)" \
		-o minicode .

build: build-web build-server
	@echo "Build complete: ./minicode"

install: build
	cp minicode /Users/admin/.local/bin/minicode
	@echo "Installed to /Users/admin/.local/bin/minicode"

clean:
	rm -f minicode
	rm -rf web/dist web/node_modules web/.solid
	rm -rf .minicode

test:
	go test ./...