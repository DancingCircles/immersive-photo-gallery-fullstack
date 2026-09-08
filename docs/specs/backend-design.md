# Immersive Photo Gallery Backend Design

## 1. Product boundary

This repository provides the content system for a public, read-only photography gallery. One owner controls ingestion, reprocessing, unpublishing, and recommendation generation. Public registration, social features, image generation, and the conversational AI assistant are outside the initial backend scope.

The backend must prioritize curation quality and traceability over daily volume. It must never lower quality or licensing gates merely to publish more content.

## 2. Architecture

Use a modular Go monolith with two binaries:

```text
cmd/api       public HTTP API
cmd/worker    asynchronous ingestion and recommendation jobs
```

Both binaries share domain and persistence packages, PostgreSQL, and S3-compatible object storage. Local development runs through Docker Compose. Qwen and storage are accessed through provider interfaces so they can be replaced without changing domain rules.

No Redis, Kubernetes, separate vector database, local vision model, or public administration UI is required initially.

## 3. Delivery phases

1. Foundation: repository structure, configuration, PostgreSQL migrations, health checks, read-only content API, tests, and Docker Compose.
2. Ingestion: Wikimedia Commons and manual imports, temporary download, licensing gates, image inspection, object storage, SHA-256 and perceptual-hash deduplication.
3. Enrichment: optional OCR, Qwen structured classification, content moderation, and the custom photography scorecard.
4. Discovery: exact filters, PostgreSQL full-text and trigram search, pgvector retrieval, recommendation generation, and retirement policy.
5. Integration: switch the existing frontend from local fixtures to this HTTP API and rename Daily Edit to Recommendation.
6. Assistant: design the user-facing AI assistant only after the backend retrieval quality has been measured.

## 4. Source policy

Initial sources are:

- Wikimedia Commons through the MediaWiki API.
- Manual file or URL import controlled by the owner.

Only public-domain, CC0, CC BY, and CC BY-SA works may be considered automatically. Each source adapter must emit normalized attribution and a license snapshot. Flickr, Unsplash, and Pexels remain policy-blocked until their storage, reuse, and automation terms are compatible with the product.

Required provenance fields are source name, source item identifier, source page URL, original media URL, author, license name, license URL, attribution text, retrieval time, and the license metadata snapshot.

## 5. Ingestion state machine

```text
discovered
  -> validating_source
  -> downloading
  -> inspecting
  -> deduplicating
  -> moderating
  -> extracting_text
  -> classifying
  -> scoring
  -> storing
  -> published
```

Any stage may transition to `retryable_failed` or `rejected`. A retryable failure is attempted at most twice after the first attempt. A final failure deletes temporary binary data and retains only source identity, stage, machine-readable rejection code, timestamps, and diagnostic metadata.

Hard rejection conditions:

- Missing or disallowed license/provenance.
- Invalid image data or dimensions below the configured minimum.
- Exact duplicate by SHA-256.
- Inferior near-duplicate identified by perceptual hash.
- Explicit sexual content, severe gore, advertisements, memes, screenshots, heavy watermarks, or detected synthetic imagery.
- Required classification fields missing after retry.
- Photography score below 60 or a critical score gate failure.

An OCR result with no detected text is valid and records `no_text_detected`; it is not a rejection reason.

## 6. Media storage

Objects are stored outside PostgreSQL:

```text
originals/{work_id}/{sha256}.{ext}
derivatives/{work_id}/thumb-{width}.webp
derivatives/{work_id}/display-{width}.webp
```

The original object is immutable. Derivatives may be regenerated. PostgreSQL stores object keys, dimensions, format, byte size, hashes, and processing version. Temporary downloads are removed after publication or rejection.

## 7. Domain model

Primary records:

- `source_items`: external identity, provenance, license snapshot, retrieval state.
- `works`: stable public identity, title, photographer, publication state, dates, category, and presentation copy.
- `media_assets`: original and derived object metadata.
- `enrichments`: immutable raw OCR/model responses with provider, model, prompt/rubric version, and generation time.
- `tags`: controlled canonical tags with type and multilingual aliases.
- `work_tags`: normalized tag assignment, confidence, source, and model version.
- `scorecards`: versioned sub-scores, evidence, confidence, total score, and gate result.
- `recommendations`: immutable dated recommendation snapshots.
- `recommendation_items`: ordered membership of exactly 12 works.
- `ingestion_jobs`: asynchronous state, attempt count, scheduling, and lease information.
- `rejection_records`: source identity and compact rejection audit without retained rejected binary data.

Public works have one of `gallery`, `recommendation_eligible`, or `retired` visibility states. Retired public IDs remain addressable as HTTP 410 records.

## 8. Controlled taxonomy

Searchable AI labels use controlled IDs rather than unrestricted model strings. Initial tag groups are:

- Subject: portrait, architecture, nature, street, documentary, still-life, abstract.
- Composition: symmetry, negative-space, leading-lines, framing, layering, repetition, central, rule-of-thirds, diagonal, minimal.
- Color: monochrome, muted, vibrant, warm, cool, complementary, analogous, high-contrast, low-contrast.
- Light: natural, artificial, soft, hard, backlit, side-lit, low-key, high-key, silhouette.
- View: close-up, medium, wide, aerial, low-angle, high-angle, eye-level.
- Orientation: landscape, portrait, square, panoramic.

Free-form model prose is stored separately for explanation and embedding. New model-proposed labels do not become canonical tags automatically.

## 9. Photography curator rubric

Create a repository-owned, versioned `photography-curator` rubric. It combines established professional dimensions rather than copying one third-party prompt. The initial weighted score is:

| Dimension | Weight |
| --- | ---: |
| Technical integrity | 15% |
| Composition intent | 25% |
| Light and tonal control | 15% |
| Color coherence | 15% |
| Visual narrative and impact | 20% |
| Originality and learning value | 10% |

The model must return JSON matching a strict schema: each dimension contains a numeric score, confidence, image-grounded evidence, and defects. The response also contains hard-gate results, total score, recommendation eligibility, rejection codes, rubric version, provider, and model version.

Thresholds:

- Below 60: reject.
- 60 through 77: publish to the regular gallery if every hard gate passes.
- 78 or higher: eligible for recommendations if every hard gate passes and required confidence is at least 0.70.

Thresholds are configuration with a version, not hard-coded business constants. Before relying on automatic publication, calibrate them against 100 to 300 accepted/rejected reference images.

## 10. Search

Phase-one ranking combines:

1. Exact structured filters.
2. Canonical tag and alias matches.
3. Weighted PostgreSQL full-text search over title, photographer, OCR, tags, and model description.
4. Trigram similarity for misspellings and partial names.

Phase four adds pgvector. Vector retrieval broadens semantic recall but never bypasses license, publication, safety, or structured-filter constraints. Final ranking combines structured relevance, text relevance, vector similarity, quality, and deterministic tie-breaking.

Supported filters include photographer, category, tag, composition, color, light, orientation, year range, and minimum quality score.

## 11. Daily recommendations

The product name is Recommendation/Featured, not Daily Edit. A scheduled job creates an immutable snapshot of exactly 12 works for each date from the entire high-quality pool, not only newly ingested works.

Quality score decides eligibility; recommendation rank decides daily placement:

```text
recommendation_rank =
  quality * 0.70
  + freshness * 0.10
  + unseen_bonus * 0.10
  + diversity_contribution * 0.10
  - recent_exposure_penalty
```

Selection constraints:

- At most one work per photographer in one snapshot.
- Avoid excessive similarity in subject, composition, and color.
- Prefer works not shown in the previous 14 days.
- If fewer than 12 candidates remain, relax the cooldown to 7 days, then 3 days.
- If the pool is still insufficient, carry forward the best items from the previous snapshot.
- Never lower the 78-point eligibility threshold to fill slots.
- Do not enable scheduled recommendations until 120 to 200 eligible works have been seeded.

The public active gallery is capped at 1,000 works. Retirement unpublishes works but does not immediately delete originals. Recommendation history, favorites if later added, and strong engagement protect works from automatic retirement.

## 12. HTTP contract

All successful responses use `{ "data": ... }`. All errors use `{ "error": { "code", "message", "requestId" } }`.

Initial public routes:

```text
GET /healthz
GET /readyz
GET /v1/works?cursor=&limit=&query=&photographer=&category=&tag=&composition=&color=&light=&orientation=&yearFrom=&yearTo=&minScore=
GET /v1/works/{id}
GET /v1/recommendations/{date}
GET /v1/recommendations/current
```

Unknown works return 404. Retired works return 410. Cursors are opaque, limits are clamped to 1 through 60, and recommendation responses contain exactly 12 ordered works once recommendations are enabled.

The existing frontend contract continues using `/v1/daily-edits/{date}` until integration phase five, when its domain names and route are migrated together.

## 13. Administration

There is no public registration or login. Initial administration is performed through owner-only CLI commands and protected internal endpoints. Administrative access must still be authenticated; Cloudflare Access or a private network boundary is preferred over building an account system.

Initial CLI commands are source sync, manual import, retry job, reprocess work, retire work, restore work, generate recommendation, and inspect rejection.

## 14. Quality and operations

- Every ingestion operation is idempotent by source identity and content hash.
- Structured logs include request ID, job ID, source item ID, and work ID where applicable.
- Database migrations are forward-only and versioned.
- External calls use bounded timeouts, retry only transient failures, and honor provider rate limits.
- Worker concurrency is configurable and defaults to one.
- API and worker shut down gracefully.
- Tests cover domain rules, repositories, handlers, migrations, provider contracts, and complete pipeline state transitions.
- Secrets never appear in committed Compose files or logs.

## 15. Deferred decisions

The production server size, hosting provider, managed versus self-hosted PostgreSQL, final Qwen model identifiers, embedding provider, storage vendor, and AI assistant interaction design are intentionally deferred. Interfaces and configuration boundaries must preserve these choices.
