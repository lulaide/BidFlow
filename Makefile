.PHONY: deps-up migrate migrate-down up demo-up down api-dev worker-dev web-dev demobot-dev test reconcile bench-read bench-bid

deps-up:
	docker compose up -d --wait mysql redis seaweedfs

migrate:
	docker compose run --rm migrate

migrate-down:
	docker compose run --rm migrate -path /migrations -database "mysql://bidflow:bidflow@tcp(mysql:3306)/bidflow?multiStatements=true" down 1

up:
	docker compose up -d --build

demo-up:
	docker compose --profile demo up -d --build

down:
	docker compose --profile demo down

api-dev:
	cd server && go run ./cmd/api

worker-dev:
	cd server && go run ./cmd/worker

web-dev:
	cd web && pnpm dev

demobot-dev:
	cd tools/demobot && TARGET_URL=http://localhost:8080 go run .

test:
	cd server && go test -count=1 -v ./...

reconcile:
	docker compose exec -T mysql mysql -ubidflow -pbidflow bidflow < scripts/loadtest/reconcile.sql

bench-read:
	k6 run -e BASE_URL=http://localhost:8080 scripts/loadtest/hot_read.js

bench-bid:
	k6 run -e BASE_URL=http://localhost:8080 scripts/loadtest/bid_race.js
