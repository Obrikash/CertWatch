.PHONY: test test-integration test-compose vet build init up down demo demo-rotate

DOCKER := $(shell command -v docker 2>/dev/null || printf '%s' "$$HOME/.docker/bin/docker")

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

init:
	python3 scripts/setup_env.py

up: init
	"$(DOCKER)" compose up --build -d --wait

down:
	"$(DOCKER)" compose down --remove-orphans

demo: init
	"$(DOCKER)" compose -f compose.yaml -f compose.demo.yaml up --build -d --wait
	python3 scripts/demo.py seed

demo-rotate:
	python3 scripts/demo.py rotate
