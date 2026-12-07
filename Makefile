.PHONY: deps-up migrate migrate-down up down api-dev worker-dev web-dev test

deps-up:
	docker compose up -d mysql redis seaweedfs

migrate:
	docker compose run --rm migrate

migrate-down:
	docker compose run --rm migrate -path /migrations -database "mysql://bidflow:bidflow@tcp(mysql:3306)/bidflow?multiStatements=true" down 1

up:
	docker compose up -d --build

down:
	docker compose down

api-dev:
	cd server && go run ./cmd/api

worker-dev:
	cd server && go run ./cmd/worker

web-dev:
	cd web && pnpm dev

test:
	cd server && go test ./...
