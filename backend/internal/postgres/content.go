package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/search"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ContentRepository is the PostgreSQL implementation of content.Repository.
type ContentRepository struct {
	pool      *pgxpool.Pool
	embedding search.EmbeddingProvider
}

// DashScope's multimodal embedding models produce useful nearest-neighbour
// scores below the generic 0.45 threshold used by many text-only models. A
// stricter floor is still necessary because low-score neighbours tend to be
// visually generic (for example, a landscape returned for an unrelated phrase).
const semanticSimilarityThreshold = 0.13

// NewContentRepository creates a public-content read adapter.
func NewContentRepository(pool *pgxpool.Pool) *ContentRepository {
	return NewContentRepositoryWithEmbedding(pool, nil)
}

// NewContentRepositoryWithEmbedding enables optional semantic retrieval while
// retaining lexical search when the provider is unavailable.
func NewContentRepositoryWithEmbedding(pool *pgxpool.Pool, embedding search.EmbeddingProvider) *ContentRepository {
	return &ContentRepository{pool: pool, embedding: embedding}
}

// ListWorks returns published works ordered by publication time and stable ID.
func (r *ContentRepository) ListWorks(ctx context.Context, filters content.WorkFilters) (content.CursorPage[content.WorkSummary], error) {
	// Search in the inexpensive lexical index first. Most user queries are
	// covered by titles, tags, and AI-generated descriptions, so there is no
	// reason to pay for an embedding request when that already yields a useful
	// result set.
	if filters.Query == "" || r.embedding == nil {
		return r.listWorksPage(ctx, filters, nil, false)
	}
	lexicalPage, err := r.listWorksPage(ctx, filters, nil, false)
	if err != nil {
		return content.CursorPage[content.WorkSummary]{}, err
	}
	// A direct keyword hit is more trustworthy than a low-confidence semantic
	// neighbour. Do not dilute an exact search such as “沙漠” with unrelated
	// architecture or portrait results just to fill the page.
	semanticPreferred := search.ShouldPreferSemantic(filters.Query)
	if lexicalResultsExist(lexicalPage) && !semanticPreferred {
		return lexicalPage, nil
	}

	// Only fall back to semantic retrieval when lexical search is empty or too
	// sparse. A provider outage must not make an otherwise valid lexical search
	// fail, so keep the first result set in that case.
	var vector []float32
	vector, err = r.embedding.Embed(ctx, search.Plan(filters.Query).Original)
	if err != nil || len(vector) == 0 {
		return lexicalPage, nil
	}
	semanticPage, err := r.listWorksPage(ctx, filters, vector, semanticPreferred)
	if err != nil || lexicalResultsExist(semanticPage) || !semanticPreferred {
		return semanticPage, err
	}
	return lexicalPage, nil
}

func (r *ContentRepository) listWorksPage(ctx context.Context, filters content.WorkFilters, vector []float32, semanticOnly bool) (content.CursorPage[content.WorkSummary], error) {
	query, args, err := listWorksQuery(filters, vector, semanticOnly)
	if err != nil {
		return content.CursorPage[content.WorkSummary]{}, err
	}
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return content.CursorPage[content.WorkSummary]{}, fmt.Errorf("postgres: list works: %w", err)
	}
	defer rows.Close()

	items := make([]content.WorkSummary, 0, filters.Limit+1)
	for rows.Next() {
		item, err := scanWorkSummary(rows)
		if err != nil {
			return content.CursorPage[content.WorkSummary]{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return content.CursorPage[content.WorkSummary]{}, fmt.Errorf("postgres: iterate works: %w", err)
	}

	page := content.CursorPage[content.WorkSummary]{Items: items}
	if len(items) > filters.Limit {
		page.Items = items[:filters.Limit]
		page.NextCursor = encodeCursor(page.Items[len(page.Items)-1])
	}
	return page, nil
}

func lexicalResultsExist(page content.CursorPage[content.WorkSummary]) bool {
	return len(page.Items) > 0 || page.NextCursor != ""
}

// GetWork returns a public work, preserving the distinction between retired and unknown IDs.
func (r *ContentRepository) GetWork(ctx context.Context, id string) (content.WorkDetail, error) {
	const query = `
		SELECT w.status, w.public_id, w.title, display.url, display.width, display.height, display.format,
			w.photographer_name, w.published_at, analysis.quality_score, analysis.confidence,
			analysis.tags, COALESCE(interpretation.content,analysis.summary), analysis.rubric_version, w.description,
			COALESCE(interpretation.localized_title,''), COALESCE(interpretation.localized_description,''),
			COALESCE(interpretation.prompt_zh,''), COALESCE(interpretation.prompt_en,''), COALESCE(interpretation.negative_prompt,''),
			attribution.creator_name, attribution.creator_url, attribution.source_url,
			attribution.license_name, COALESCE(NULLIF(attribution.license_url, ''), attribution.source_url)
		FROM works w
		JOIN work_assets display ON display.work_id = w.id AND display.kind = 'display'
		JOIN work_analyses analysis ON analysis.work_id = w.id
		LEFT JOIN work_interpretations interpretation ON interpretation.work_id = w.id
		JOIN work_attributions attribution ON attribution.work_id = w.id
		WHERE w.public_id = $1`

	var status string
	var detail content.WorkDetail
	var rawTags []byte
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&status, &detail.ID, &detail.Title, &detail.Image.URL, &detail.Image.Width, &detail.Image.Height, &detail.Image.Format,
		&detail.Photographer, &detail.PublishedAt, &detail.Analysis.QualityScore, &detail.Analysis.Confidence,
		&rawTags, &detail.Analysis.Summary, &detail.Analysis.RubricVersion, &detail.Description,
		&detail.LocalizedTitle, &detail.LocalizedDescription, &detail.PromptZH, &detail.PromptEN, &detail.NegativePrompt,
		&detail.Attribution.CreatorName, &detail.Attribution.CreatorURL, &detail.Attribution.SourceURL,
		&detail.Attribution.LicenseName, &detail.Attribution.LicenseURL,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return content.WorkDetail{}, content.ErrNotFound
	}
	if err != nil {
		return content.WorkDetail{}, fmt.Errorf("postgres: get work: %w", err)
	}
	if status == "retired" {
		return content.WorkDetail{}, content.ErrRetired
	}
	if status != "published" {
		return content.WorkDetail{}, content.ErrNotFound
	}
	if err := json.Unmarshal(rawTags, &detail.Analysis.Tags); err != nil {
		return content.WorkDetail{}, fmt.Errorf("postgres: decode work tags: %w", err)
	}
	return detail, nil
}

// GetRecommendation returns a dated published recommendation snapshot.
func (r *ContentRepository) GetRecommendation(ctx context.Context, date string) (content.Recommendation, error) {
	return r.recommendation(ctx, "r.recommendation_date = $1", date)
}

// GetCurrentRecommendation returns the latest published recommendation snapshot.
func (r *ContentRepository) GetCurrentRecommendation(ctx context.Context) (content.Recommendation, error) {
	// Restrict the item query to one snapshot. Ordering the joined rows alone
	// would also return every older published snapshot, which violates the
	// public endpoint's 12-item invariant once history exists.
	return r.recommendation(ctx, `r.id = (
		SELECT id FROM recommendations
		WHERE status = 'published'
		ORDER BY published_at DESC, id DESC
		LIMIT 1
	)`)
}

func (r *ContentRepository) recommendation(ctx context.Context, condition string, args ...any) (content.Recommendation, error) {
	query := `
		SELECT r.recommendation_date::text, r.created_at, item.position, item.reason,
			w.public_id, w.title, thumbnail.url, thumbnail.width, thumbnail.height, thumbnail.format,
			w.photographer_name, w.published_at, analysis.quality_score, analysis.confidence,
			analysis.tags, COALESCE(interpretation.content,analysis.summary), analysis.rubric_version
		FROM recommendations r
		JOIN recommendation_items item ON item.recommendation_id = r.id
		JOIN works w ON w.id = item.work_id AND w.status = 'published'
		JOIN work_assets thumbnail ON thumbnail.work_id = w.id AND thumbnail.kind = 'thumbnail'
		JOIN work_analyses analysis ON analysis.work_id = w.id
		LEFT JOIN work_interpretations interpretation ON interpretation.work_id = w.id
		WHERE r.status = 'published' AND ` + condition + `
		ORDER BY r.published_at DESC, item.position ASC`
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return content.Recommendation{}, fmt.Errorf("postgres: get recommendation: %w", err)
	}
	defer rows.Close()

	var recommendation content.Recommendation
	for rows.Next() {
		var item content.RecommendationItem
		var rawTags []byte
		if err := rows.Scan(
			&recommendation.Date, &recommendation.CreatedAt, &item.Position, &item.Reason,
			&item.Work.ID, &item.Work.Title, &item.Work.Image.URL, &item.Work.Image.Width, &item.Work.Image.Height, &item.Work.Image.Format,
			&item.Work.Photographer, &item.Work.PublishedAt, &item.Work.Analysis.QualityScore, &item.Work.Analysis.Confidence,
			&rawTags, &item.Work.Analysis.Summary, &item.Work.Analysis.RubricVersion,
		); err != nil {
			return content.Recommendation{}, fmt.Errorf("postgres: scan recommendation: %w", err)
		}
		if err := json.Unmarshal(rawTags, &item.Work.Analysis.Tags); err != nil {
			return content.Recommendation{}, fmt.Errorf("postgres: decode recommendation tags: %w", err)
		}
		recommendation.Items = append(recommendation.Items, item)
	}
	if err := rows.Err(); err != nil {
		return content.Recommendation{}, fmt.Errorf("postgres: iterate recommendation: %w", err)
	}
	if len(recommendation.Items) == 0 {
		return content.Recommendation{}, content.ErrRecommendationUnavailable
	}
	return recommendation, nil
}

func listWorksQuery(filters content.WorkFilters, vector []float32, semanticOnly bool) (string, []any, error) {
	const selectWorks = `
		SELECT w.public_id, w.title, thumbnail.url, thumbnail.width, thumbnail.height, thumbnail.format,
			w.photographer_name, w.published_at, analysis.quality_score, analysis.confidence,
			analysis.tags, COALESCE(interpretation.content,analysis.summary), analysis.rubric_version
		FROM works w
		LEFT JOIN work_search_documents search_document ON search_document.work_id = w.id
		JOIN work_assets thumbnail ON thumbnail.work_id = w.id AND thumbnail.kind = 'thumbnail'
		JOIN work_analyses analysis ON analysis.work_id = w.id
		LEFT JOIN work_interpretations interpretation ON interpretation.work_id = w.id
		WHERE w.status = 'published'`

	conditions := make([]string, 0, 7)
	args := make([]any, 0, 8)
	queryPlan := search.Plan(filters.Query)
	queryArg := 0
	vectorArg := 0
	if queryPlan.Original != "" {
		if semanticOnly && len(vector) > 0 {
			args = append(args, vectorLiteral(vector))
			vectorArg = len(args)
			conditions = append(conditions, fmt.Sprintf("search_document.embedding IS NOT NULL AND 1 - (search_document.embedding <=> $%d::vector) >= %s", vectorArg, strconv.FormatFloat(semanticSimilarityThreshold, 'f', 2, 64)))
		} else {
			args = append(args, queryPlan.Original)
			queryArg = len(args)
			groups := make([]string, 0, len(queryPlan.Groups))
			for _, group := range queryPlan.Groups {
				matches := make([]string, 0, len(group))
				for _, term := range group {
					args = append(args, "%"+term+"%")
					matches = append(matches, fmt.Sprintf("search_document.search_text ILIKE $%d", len(args)))
				}
				groups = append(groups, "("+strings.Join(matches, " OR ")+")")
			}
			lexical := "(" + strings.Join(groups, " AND ") + ")"
			if len(vector) > 0 {
				args = append(args, vectorLiteral(vector))
				vectorArg = len(args)
				conditions = append(conditions, fmt.Sprintf("(%s OR (search_document.embedding IS NOT NULL AND 1 - (search_document.embedding <=> $%d::vector) >= %s))", lexical, vectorArg, strconv.FormatFloat(semanticSimilarityThreshold, 'f', 2, 64)))
			} else {
				conditions = append(conditions, lexical)
			}
		}
	}
	for _, filter := range []struct{ group, value string }{
		{"subject", filters.Subject}, {"composition", filters.Composition}, {"color", filters.Color}, {"light", filters.Light}, {"orientation", filters.Orientation},
	} {
		if filter.value == "" {
			continue
		}
		args = append(args, filter.group, filter.value)
		conditions = append(conditions, fmt.Sprintf(`EXISTS (
			SELECT 1 FROM work_tags wt JOIN tags t ON t.id = wt.tag_id
			WHERE wt.work_id = w.id AND t.group_name = $%d AND t.slug = $%d
		)`, len(args)-1, len(args)))
	}
	if filters.Cursor != "" {
		cursor, err := decodeCursor(filters.Cursor)
		if err != nil {
			return "", nil, err
		}
		args = append(args, cursor.PublishedAt, cursor.ID)
		conditions = append(conditions, fmt.Sprintf("(w.published_at < $%d OR (w.published_at = $%d AND w.public_id < $%d))", len(args)-1, len(args)-1, len(args)))
	}
	args = append(args, filters.Limit+1)
	query := selectWorks
	if len(conditions) > 0 {
		query += " AND " + strings.Join(conditions, " AND ")
	}
	if semanticOnly && vectorArg > 0 {
		query += fmt.Sprintf(" ORDER BY COALESCE(1 - (search_document.embedding <=> $%d::vector), 0) DESC, w.published_at DESC, w.public_id DESC LIMIT $%d", vectorArg, len(args))
	} else if queryArg > 0 {
		order := fmt.Sprintf("GREATEST(similarity(search_document.search_text, $%d), ts_rank(to_tsvector('simple', search_document.search_text), websearch_to_tsquery('simple', $%d))", queryArg, queryArg)
		if vectorArg > 0 {
			order += fmt.Sprintf(", COALESCE(1 - (search_document.embedding <=> $%d::vector), 0)", vectorArg)
		}
		query += fmt.Sprintf(" ORDER BY "+order+") DESC, w.published_at DESC, w.public_id DESC LIMIT $%d", len(args))
	} else {
		query += fmt.Sprintf(" ORDER BY w.published_at DESC, w.public_id DESC LIMIT $%d", len(args))
	}
	return query, args, nil
}

func vectorLiteral(vector []float32) string {
	values := make([]string, len(vector))
	for index, value := range vector {
		values[index] = strconv.FormatFloat(float64(value), 'g', -1, 32)
	}
	return "[" + strings.Join(values, ",") + "]"
}

func scanWorkSummary(rows pgx.Rows) (content.WorkSummary, error) {
	var work content.WorkSummary
	var rawTags []byte
	err := rows.Scan(
		&work.ID, &work.Title, &work.Image.URL, &work.Image.Width, &work.Image.Height, &work.Image.Format,
		&work.Photographer, &work.PublishedAt, &work.Analysis.QualityScore, &work.Analysis.Confidence,
		&rawTags, &work.Analysis.Summary, &work.Analysis.RubricVersion,
	)
	if err != nil {
		return content.WorkSummary{}, fmt.Errorf("postgres: scan work: %w", err)
	}
	if err := json.Unmarshal(rawTags, &work.Analysis.Tags); err != nil {
		return content.WorkSummary{}, fmt.Errorf("postgres: decode work tags: %w", err)
	}
	return work, nil
}

type cursor struct {
	Version     int       `json:"v"`
	PublishedAt time.Time `json:"p"`
	ID          string    `json:"i"`
}

func encodeCursor(work content.WorkSummary) string {
	payload, _ := json.Marshal(cursor{Version: 1, PublishedAt: work.PublishedAt, ID: work.ID})
	return base64.RawURLEncoding.EncodeToString(payload)
}

func decodeCursor(encoded string) (cursor, error) {
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return cursor{}, fmt.Errorf("content: invalid cursor")
	}
	var parsed cursor
	if err := json.Unmarshal(payload, &parsed); err != nil || parsed.Version != 1 || parsed.ID == "" || parsed.PublishedAt.IsZero() {
		return cursor{}, fmt.Errorf("content: invalid cursor")
	}
	return parsed, nil
}
