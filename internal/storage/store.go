package storage

import (
	"context"
	"errors"
	"io"
)

var ErrImmutableObjectExists = errors.New("storage: immutable object already exists")

type Object struct {
	Key, ETag, ContentType string
	Size                   int64
}
type ObjectStore interface {
	PutImmutable(context.Context, string, io.Reader, int64, string) (Object, error)
	Delete(context.Context, string) error
}

// Reader exposes immutable object bytes without exposing object-store credentials.
type Reader interface {
	Open(context.Context, string) (io.ReadCloser, Object, error)
}
