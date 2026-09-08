.PHONY: test vet compose-up compose-down migrate smoke

test:
	go test ./...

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
