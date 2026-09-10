package postgres

import (
	"context"
	"fmt"
	"io"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PublicImageStore resolves only a published work's display derivative before
// opening its private immutable object. Original assets and drafts stay hidden.
type PublicImageStore struct {
	pool    *pgxpool.Pool
	objects storage.Reader
}

func NewPublicImageStore(pool *pgxpool.Pool, objects storage.Reader) *PublicImageStore {
	return &PublicImageStore{pool: pool, objects: objects}
}

func (s *PublicImageStore) OpenPublishedDisplay(ctx context.Context, publicID string) (io.ReadCloser, storage.Object, error) {
	var key string
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(asset.object_key,'') FROM works work
		JOIN work_assets asset ON asset.work_id=work.id AND asset.kind='display'
		WHERE work.public_id=$1 AND work.status='published'`, publicID).Scan(&key)
	if err == pgx.ErrNoRows || key == "" {
		return nil, storage.Object{}, content.ErrNotFound
	}
	if err != nil {
		return nil, storage.Object{}, fmt.Errorf("postgres: find public display: %w", err)
	}
	body, object, err := s.objects.Open(ctx, key)
	if err != nil {
		return nil, storage.Object{}, fmt.Errorf("postgres: open public display: %w", err)
	}
	return body, object, nil
}
