package httpapi

import (
	"context"
	"net/http"
	"time"
)

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	writeData(w, http.StatusOK, map[string]string{"status": "ok"})
}

func readyHandler(readiness func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := readiness(ctx); err != nil {
			writeError(w, http.StatusServiceUnavailable, "NOT_READY", "service is not ready", requestID(r.Context()))
			return
		}
		writeData(w, http.StatusOK, map[string]string{"status": "ready"})
	}
}
