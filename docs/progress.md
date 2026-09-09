# Backend Delivery Progress

Last updated: 2026-09-09

## Status legend

- `[ ]` Not started
- `[~]` In progress
- `[x]` Complete and verified
- `[!]` Blocked or requires a decision

## Planning

- [x] Product and architecture interview completed.
- [x] Existing frontend API contract reviewed.
- [x] Source API policy researched.
- [x] Photography scoring references researched.
- [x] Backend design specification written.
- [x] V1 foundation implementation plan written.

## V1: Foundation

- [x] Initialize Go module and engineering configuration.
- [x] Implement validated environment configuration.
- [x] Add API and worker entry points with graceful shutdown.
- [x] Add PostgreSQL schema and migration runner.
- [x] Implement health and readiness endpoints.
- [x] Implement public work list/detail queries.
- [x] Implement dated/current recommendation queries.
- [x] Add Docker Compose development environment.
- [x] Add unit, repository, handler, and migration tests.
- [x] Verify `go test ./...`, `go vet ./...`, Compose configuration, and API smoke tests.

## V2: Ingestion

- [x] Write a dedicated implementation plan.
- [x] Implement Wikimedia Commons source adapter.
- [x] Implement manual import adapter.
- [x] Implement provenance and license gates.
- [x] Implement temporary media download and inspection.
- [x] Implement SHA-256 and perceptual-hash deduplication.
- [x] Implement S3-compatible original and derivative storage.
- [x] Implement rejection audit and retry policy.

## V3: AI enrichment

- [ ] Write a dedicated implementation plan.
- [ ] Define Qwen provider contract and strict JSON schemas.
- [ ] Implement OCR with valid no-text results.
- [ ] Implement controlled taxonomy classification.
- [ ] Create the versioned `photography-curator` rubric.
- [ ] Implement content safety and synthetic-image gates.
- [ ] Calibrate thresholds against a curated reference set.

## V4: Discovery and recommendations

- [ ] Write a dedicated implementation plan.
- [ ] Implement exact filters, GIN full-text indexes, and trigram matching.
- [ ] Add pgvector migrations and semantic retrieval.
- [ ] Implement deterministic hybrid ranking.
- [ ] Implement daily 12-work recommendation snapshots and cooldown fallback.
- [ ] Implement the 1,000-work retirement policy.

## V5: Frontend integration

- [ ] Write a dedicated implementation plan shared with the frontend repository.
- [ ] Replace Daily Edit naming with Recommendation/Featured.
- [ ] Update the frontend contract to `/v1/recommendations/*`.
- [ ] Enable the HTTP content source and run end-to-end tests.

## V6: AI assistant

- [ ] Validate retrieval quality before designing the assistant.
- [ ] Define assistant scope and interaction design.
- [ ] Return grounded work cards, match reasons, attribution, and refinements.
- [ ] Do not add image generation.

## Deferred decisions

- [!] Production server and hosting topology.
- [!] PostgreSQL hosting choice.
- [!] S3-compatible storage vendor.
- [!] Final Qwen model and embedding provider identifiers.
- [!] Remote Git repository visibility and URL.
