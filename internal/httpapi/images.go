package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
)

func workImageHandler(source ImageSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, object, err := source.OpenPublishedDisplay(r.Context(), r.PathValue("id"))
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
