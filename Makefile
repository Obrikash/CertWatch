.PHONY: test test-integration test-compose vet build up down

test:
	cd backend && go test -race ./...

test-integration:
	@test -n "$(TEST_DATABASE_URL)" || (echo 'Set TEST_DATABASE_URL to a disposable PostgreSQL database'; exit 1)
	cd backend && go test -race -count=1 ./...

test-compose:
	python3 tests/compose_test.py

vet:
	cd backend && go vet ./...

build:
	cd backend && go build -o ../bin/server ./cmd/server

up:
	docker compose up --build -d

down:
	docker compose down
