.PHONY: test integration-test vet compose-up compose-down migrate smoke owner-help

test:
	go test ./...

integration-test:
	pwsh -File scripts/test-integration.ps1

vet:
	go vet ./...

compose-up:
	docker compose up --build -d

compose-down:
	docker compose down

migrate:
	go run ./cmd/api

smoke:
	pwsh -File scripts/smoke.ps1

owner-help:
	go run ./cmd/owner --help
