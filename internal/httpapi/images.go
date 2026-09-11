package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
)

func workImageHandler(source ImageSource) http.HandlerFunc {
	return workDerivativeHandler(source.OpenPublishedDisplay)
}

func workThumbnailHandler(source ImageSource) http.HandlerFunc {
	return workDerivativeHandler(source.OpenPublishedThumbnail)
}

func workDerivativeHandler(open func(context.Context, string) (io.ReadCloser, storage.Object, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, object, err := open(r.Context(), r.PathValue("id"))
		if errors.Is(err, content.ErrNotFound) {
			writeError(w, http.StatusNotFound, "WORK_NOT_FOUND", "work was not found", requestID(r.Context()))
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error", requestID(r.Context()))
			return
		}
		defer body.Close()
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", object.ContentType)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		if object.Size > 0 {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", object.Size))
		}
		_, _ = io.Copy(w, body)
	}
}
