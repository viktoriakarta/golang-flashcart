ifneq (,$(wildcard .env))
include .env
export
endif
API_PORT ?= 8080
DB_PORT ?= 55433
ADDR ?= 127.0.0.1:$(API_PORT)
DATABASE_URL ?= postgres://flashcart:local-dev-only@127.0.0.1:$(DB_PORT)/flashcart?sslmode=disable
MIGRATE_DSN := postgres://flashcart:local-dev-only@db:5432/flashcart?sslmode=disable
.PHONY: help deps run env-up env-down migrate-up migrate-down deploy undeploy logs ps test test-postgres vet build loadtest
help:
	@echo 'make run | deps | env-up | migrate-up | deploy | env-down'
	@echo 'make test | test-postgres | vet | build | loadtest | logs | ps'
deps:
	go mod tidy
run:
	ADDR='$(ADDR)' DATABASE_URL='$(DATABASE_URL)' go run ./cmd/flashcart
env-up:
	docker compose up -d --wait db
env-down:
	docker compose down
migrate-up: env-up
	docker compose run --rm --no-deps migrate
migrate-down:
	@test '$(confirm)' = yes || (echo 'Use make migrate-down confirm=yes only on a disposable DB.'; exit 1)
	docker compose run --rm migrate -path /migrations -database '$(MIGRATE_DSN)' down 1
deploy:
	docker compose up --build -d
undeploy: env-down
logs:
	docker compose logs -f api
ps:
	docker compose ps -a
test:
	go test -race -count=1 ./...
test-postgres:
	@test -n "$$TEST_DATABASE_URL" || (echo 'Set TEST_DATABASE_URL to a disposable database.'; exit 1)
	go test -race -count=1 ./...
vet:
	go vet ./...
build:
	mkdir -p bin
	go build -o bin/flashcart ./cmd/flashcart
loadtest:
	go run ./cmd/loadtest -url http://127.0.0.1:$(API_PORT) -n 100 -stock 20
