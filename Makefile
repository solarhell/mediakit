.PHONY: proto test build dev-backend dev-web dev-worker

proto:
	buf lint
	buf generate

test:
	cd backend && go test ./...
	cd proxy-worker && cargo test

build:
	cd backend && go build -o bin/mediakit ./cmd/mediakit
	cd proxy-worker && cargo check
	cd web && pnpm run build

dev-backend:
	cd backend && go run ./cmd/mediakit -mode all -addr 127.0.0.1:8080

dev-web:
	cd web && pnpm run dev

dev-worker:
	cd proxy-worker && npx wrangler dev --port 8787
