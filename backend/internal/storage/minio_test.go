package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNewMinIORequiresEndpointAndBucket(t *testing.T) {
	t.Parallel()

	if _, err := NewMinIO("", "bucket", "access", "secret", false); err == nil {
		t.Fatal("NewMinIO accepted an empty endpoint")
	}
	if _, err := NewMinIO("localhost:9000", "", "access", "secret", false); err == nil {
		t.Fatal("NewMinIO accepted an empty bucket")
	}
}

func TestMinIOPutImmutable(t *testing.T) {
	endpoint := os.Getenv("TEST_MINIO_ENDPOINT")
	if endpoint == "" {
		t.Skip("set TEST_MINIO_ENDPOINT to run against MinIO")
	}

	store, err := NewMinIO(
		endpoint,
		os.Getenv("TEST_MINIO_BUCKET"),
		os.Getenv("TEST_MINIO_ACCESS_KEY"),
		os.Getenv("TEST_MINIO_SECRET_KEY"),
		strings.EqualFold(os.Getenv("TEST_MINIO_USE_SSL"), "true"),
	)
	if err != nil {
		t.Fatalf("NewMinIO: %v", err)
	}

	ctx := context.Background()
	key := fmt.Sprintf("tests/%d-immutable.txt", time.Now().UnixNano())
	t.Cleanup(func() {
		if err := store.Delete(ctx, key); err != nil {
			t.Errorf("cleanup object: %v", err)
		}
	})

	body := []byte("immutable media")
	object, err := store.PutImmutable(ctx, key, bytes.NewReader(body), int64(len(body)), "text/plain")
	if err != nil {
		t.Fatalf("PutImmutable: %v", err)
	}
	if object.Key != key || object.Size != int64(len(body)) || object.ContentType != "text/plain" || object.ETag == "" {
		t.Fatalf("unexpected stored object: %+v", object)
	}

	_, err = store.PutImmutable(ctx, key, bytes.NewReader(body), int64(len(body)), "text/plain")
	if !errors.Is(err, ErrImmutableObjectExists) {
		t.Fatalf("second immutable write error = %v, want ErrImmutableObjectExists", err)
	}

	opened, openedObject, err := store.Open(ctx, key)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer opened.Close()
	got, err := io.ReadAll(opened)
	if err != nil {
		t.Fatalf("read opened object: %v", err)
	}
	if !bytes.Equal(got, body) || openedObject.ContentType != "text/plain" || openedObject.Size != int64(len(body)) {
		t.Fatalf("opened object = %q, %+v", got, openedObject)
	}
}
