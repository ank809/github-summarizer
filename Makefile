.PHONY: dev backend frontend install test

# Run the Go backend (:8080) and the Next.js frontend (:3000) together.
dev:
	@trap 'kill 0' INT TERM; \
	(cd backend && go run .) & \
	(cd frontend && npm run dev) & \
	wait

backend:
	cd backend && go run .

frontend:
	cd frontend && npm run dev

install:
	cd backend && go mod download
	cd frontend && npm install

test:
	cd backend && go vet ./... && go test ./...
	cd frontend && npx tsc --noEmit && npx eslint src
