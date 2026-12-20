package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/analysis"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/search"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AnalysisRepository persists simple image analysis and its retry metadata.
// It is deliberately not a queue: a failed work remains an ordinary draft.
type AnalysisRepository struct {
	pool      *pgxpool.Pool
	model     string
	embedding search.EmbeddingProvider
	media     storage.Reader
}

func NewAnalysisRepository(pool *pgxpool.Pool, model string) *AnalysisRepository {
	return NewAnalysisRepositoryWithEmbedding(pool, model, nil)
}

func NewAnalysisRepositoryWithEmbedding(pool *pgxpool.Pool, model string, embedding search.EmbeddingProvider) *AnalysisRepository {
	return &AnalysisRepository{pool: pool, model: model, embedding: embedding}
}

func NewAnalysisRepositoryWithEmbeddingAndMedia(pool *pgxpool.Pool, model string, embedding search.EmbeddingProvider, media storage.Reader) *AnalysisRepository {
	return &AnalysisRepository{pool: pool, model: model, embedding: embedding, media: media}
}

func (r *AnalysisRepository) Save(ctx context.Context, workID string, result analysis.Result) error {
	controlled := controlledTags(result.Tags)
	tags, err := json.Marshal(searchTags(result.Tags))
	if err != nil {
		return fmt.Errorf("postgres: encode analysis tags: %w", err)
	}
	rubric, err := json.Marshal(result.Rubric)
	if err != nil {
		return fmt.Errorf("postgres: encode analysis rubric: %w", err)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin save analysis: %w", err)
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO work_analyses (work_id,quality_score,confidence,tags,summary,rubric_version,provider,model_version,raw_response,ocr_text,rubric)
		VALUES ($1,$2,$3,$4::jsonb,$5,'exhibition-v2','deepseek',$6,$7::jsonb,$8,$7::jsonb)
		ON CONFLICT (work_id) DO UPDATE SET quality_score=EXCLUDED.quality_score,confidence=EXCLUDED.confidence,tags=EXCLUDED.tags,summary=EXCLUDED.summary,rubric_version=EXCLUDED.rubric_version,provider=EXCLUDED.provider,model_version=EXCLUDED.model_version,raw_response=EXCLUDED.raw_response,ocr_text=EXCLUDED.ocr_text,rubric=EXCLUDED.rubric,created_at=now()`,
		workID, result.QualityScore, result.Confidence, string(tags), result.Commentary, r.model, string(rubric), result.OCR)
	if err != nil {
		return fmt.Errorf("postgres: save analysis: %w", err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM work_analysis_failures WHERE work_id=$1`, workID); err != nil {
		return fmt.Errorf("postgres: clear analysis failure: %w", err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM work_tags WHERE work_id=$1`, workID); err != nil {
		return fmt.Errorf("postgres: clear work tags: %w", err)
	}
	for _, tag := range controlled {
		var id string
		if err = tx.QueryRow(ctx, `INSERT INTO tags (group_name,slug,label) VALUES ($1,$2,$3) ON CONFLICT (group_name,slug) DO UPDATE SET label=EXCLUDED.label RETURNING id`, tag.Group, tag.Slug, tag.Label).Scan(&id); err != nil {
			return fmt.Errorf("postgres: save controlled tag: %w", err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO work_tags (work_id,tag_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, workID, id); err != nil {
			return fmt.Errorf("postgres: attach controlled tag: %w", err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit analysis: %w", err)
	}
	// Search indexing is auxiliary. A provider outage must not turn a durable
	// scoring result back into a failed enrichment job; the worker backfill can
	// retry indexing independently.
	_ = refreshSearchDocument(ctx, r.pool, workID, r.embedding, r.media)
	return nil
}

// searchTags preserves the model's validated descriptive tags for display and
// free-text retrieval. controlledTags remains the authority for fixed filter
// facets such as subject, color, and orientation.
func searchTags(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	result := make([]string, 0, len(raw))
	for _, value := range raw {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if value == "" || seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, value)
	}
	return result
}

type controlledTag struct{ Group, Slug, Label string }

func controlledTags(raw []string) []controlledTag {
	lookup := map[string]controlledTag{
		"landscape": {"subject", "landscape", "landscape"}, "风景": {"subject", "landscape", "landscape"}, "mountain": {"subject", "landscape", "landscape"}, "山": {"subject", "landscape", "landscape"}, "alpine": {"subject", "landscape", "landscape"}, "valley": {"subject", "landscape", "landscape"}, "river": {"subject", "landscape", "landscape"}, "architecture": {"subject", "architecture", "architecture"}, "建筑": {"subject", "architecture", "architecture"}, "portrait": {"subject", "portrait", "portrait"}, "人物": {"subject", "portrait", "portrait"}, "street": {"subject", "street", "street"}, "街头": {"subject", "street", "street"}, "village": {"subject", "settlement", "settlement"}, "wildlife": {"subject", "nature", "nature"}, "nature": {"subject", "nature", "nature"}, "自然": {"subject", "nature", "nature"},
		"leading-lines": {"composition", "leading-lines", "leading lines"}, "引导线": {"composition", "leading-lines", "leading lines"}, "diagonal": {"composition", "diagonal", "diagonal"}, "对角线": {"composition", "diagonal", "diagonal"}, "symmetry": {"composition", "symmetry", "symmetry"}, "对称": {"composition", "symmetry", "symmetry"}, "negative-space": {"composition", "negative-space", "negative space"}, "留白": {"composition", "negative-space", "negative space"},
		"warm": {"color", "warm", "warm"}, "暖色": {"color", "warm", "warm"}, "cool": {"color", "cool", "cool"}, "冷色": {"color", "cool", "cool"}, "green": {"color", "green", "green"}, "绿色": {"color", "green", "green"}, "blue": {"color", "blue", "blue"}, "蓝色": {"color", "blue", "blue"}, "monochrome": {"color", "monochrome", "monochrome"}, "黑白": {"color", "monochrome", "monochrome"},
		"soft-light": {"light", "soft", "soft light"}, "柔光": {"light", "soft", "soft light"}, "backlit": {"light", "backlit", "backlit"}, "逆光": {"light", "backlit", "backlit"}, "overcast": {"light", "overcast", "overcast"}, "阴天": {"light", "overcast", "overcast"}, "night": {"light", "night", "night"}, "夜景": {"light", "night", "night"},
		"horizontal": {"orientation", "landscape", "horizontal"}, "横幅": {"orientation", "landscape", "horizontal"}, "vertical": {"orientation", "portrait", "vertical"}, "竖幅": {"orientation", "portrait", "vertical"}, "square": {"orientation", "square", "square"}, "方形": {"orientation", "square", "square"},
	}
	seen := map[string]bool{}
	result := make([]controlledTag, 0, len(raw))
	for _, value := range raw {
		key := strings.ToLower(strings.TrimSpace(value))
		tag, ok := lookup[key]
		if !ok || seen[tag.Group+":"+tag.Slug] {
			continue
		}
		seen[tag.Group+":"+tag.Slug] = true
		result = append(result, tag)
	}
	return result
}

// InterpretationInput is deliberately sourced from the scoring record: the
// second skill sees visible evidence but does not ask the vision model to read
// the image again.
func (r *AnalysisRepository) InterpretationInput(ctx context.Context, workID string) (string, string, analysis.ModelResult, error) {
	var title, description, rawRubric string
	err := r.pool.QueryRow(ctx, `SELECT work.title,work.description,analysis.rubric::text FROM works work JOIN work_analyses analysis ON analysis.work_id=work.id WHERE work.id=$1`, workID).Scan(&title, &description, &rawRubric)
	if err != nil {
		return "", "", analysis.ModelResult{}, fmt.Errorf("postgres: interpretation input: %w", err)
	}
	var rubric analysis.ModelResult
	if err := json.Unmarshal([]byte(rawRubric), &rubric); err != nil {
		return "", "", analysis.ModelResult{}, fmt.Errorf("postgres: decode interpretation rubric: %w", err)
	}
	return title, description, rubric, nil
}

func (r *AnalysisRepository) SaveInterpretation(ctx context.Context, workID string, interpretation analysis.Interpretation) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO work_interpretations (work_id,content,localized_title,localized_description,prompt_zh,prompt_en,negative_prompt,prompt_version,provider,model_version) VALUES ($1,$2,$3,$4,$5,$6,$7,'photography-multimodal-v1','deepseek',$8)
		ON CONFLICT (work_id) DO UPDATE SET content=EXCLUDED.content,localized_title=EXCLUDED.localized_title,localized_description=EXCLUDED.localized_description,prompt_zh=EXCLUDED.prompt_zh,prompt_en=EXCLUDED.prompt_en,negative_prompt=EXCLUDED.negative_prompt,prompt_version=EXCLUDED.prompt_version,provider=EXCLUDED.provider,model_version=EXCLUDED.model_version,created_at=now()`, workID, interpretation.Content, interpretation.LocalizedTitle, interpretation.LocalizedDescription, interpretation.PromptZH, interpretation.PromptEN, interpretation.NegativePrompt, r.model)
	if err != nil {
		return fmt.Errorf("postgres: save interpretation: %w", err)
	}
	_ = refreshSearchDocument(ctx, r.pool, workID, r.embedding, r.media)
	return nil
}

// RebuildSearchDocuments backfills the search index for existing works after
// enabling an embedding provider or changing its model.
func (r *AnalysisRepository) RebuildSearchDocuments(ctx context.Context) error {
	if r.embedding == nil {
		return nil
	}
	return rebuildSearchDocuments(ctx, r.pool, r.embedding, r.media)
}

var _ analysis.Repository = (*AnalysisRepository)(nil)
