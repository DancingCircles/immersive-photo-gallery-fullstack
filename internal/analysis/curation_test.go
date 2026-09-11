package analysis

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestExhibitionCuratorReadsTransientImageAndReturnsDecision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "candidate.jpg")
	if err := os.WriteFile(path, []byte("image"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := &curationClient{result: CurationResult{Accepted: true, Reason: "人物与环境形成明确叙事"}}
	curator, err := NewExhibitionCurator(client)
	if err != nil {
		t.Fatal(err)
	}

	decision, err := curator.Review(context.Background(), path, "image/jpeg")

	if err != nil || !decision.Accepted || client.contentType != "image/jpeg" || string(client.bytes) != "image" {
		t.Fatalf("Review = %+v, %v; client = %+v", decision, err, client)
	}
}

func TestExhibitionCuratorRejectsEmptyReason(t *testing.T) {
	path := filepath.Join(t.TempDir(), "candidate.jpg")
	if err := os.WriteFile(path, []byte("image"), 0o600); err != nil {
		t.Fatal(err)
	}
	curator, err := NewExhibitionCurator(&curationClient{result: CurationResult{Accepted: false}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = curator.Review(context.Background(), path, "image/jpeg")

	if !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("Review error = %v, want invalid result", err)
	}
}

type curationClient struct {
	result      CurationResult
	err         error
	bytes       []byte
	contentType string
}

func (c *curationClient) Curate(_ context.Context, image Image) (CurationResult, error) {
	c.bytes, c.contentType = image.Bytes, image.ContentType
	return c.result, c.err
}
