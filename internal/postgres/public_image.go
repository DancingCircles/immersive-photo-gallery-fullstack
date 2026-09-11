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

// PublicImageStore resolves a published work derivative before opening its
// private immutable object. Original assets and drafts stay hidden.
type PublicImageStore struct {
	pool    *pgxpool.Pool
	objects storage.Reader
}

func NewPublicImageStore(pool *pgxpool.Pool, objects storage.Reader) *PublicImageStore {
	return &PublicImageStore{pool: pool, objects: objects}
}

func (s *PublicImageStore) OpenPublishedDisplay(ctx context.Context, publicID string) (io.ReadCloser, storage.Object, error) {
	return s.openPublishedDerivative(ctx, publicID, "display")
}

func (s *PublicImageStore) OpenPublishedThumbnail(ctx context.Context, publicID string) (io.ReadCloser, storage.Object, error) {
	return s.openPublishedDerivative(ctx, publicID, "thumbnail")
}

func (s *PublicImageStore) openPublishedDerivative(ctx context.Context, publicID, kind string) (io.ReadCloser, storage.Object, error) {
	var key string
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(asset.object_key,'') FROM works work
		JOIN work_assets asset ON asset.work_id=work.id AND asset.kind=$2
		WHERE work.public_id=$1 AND work.status='published'`, publicID, kind).Scan(&key)
	if err == pgx.ErrNoRows || key == "" {
		return nil, storage.Object{}, content.ErrNotFound
	}
	if err != nil {
		return nil, storage.Object{}, fmt.Errorf("postgres: find public %s: %w", kind, err)
	}
	body, object, err := s.objects.Open(ctx, key)
	if err != nil {
		return nil, storage.Object{}, fmt.Errorf("postgres: open public %s: %w", kind, err)
	}
	return body, object, nil
}
