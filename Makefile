.PHONY: build frontend backend test check dev-backend dev-frontend

build: frontend backend

frontend:
	cd frontend && npm ci && npm run build

backend:
	CGO_ENABLED=0 go build -trimpath -o bitfamine ./cmd/bitfamine

test:
	go test ./...

check:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test ./...
	cd frontend && npx biome ci . && npx tsc --noEmit

# Run both in two terminals; Vite proxies /api to the Go server.
dev-backend:
	BITFAMINE_SECURE_COOKIES=false go run ./cmd/bitfamine serve

dev-frontend:
	cd frontend && npm run dev
