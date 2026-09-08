package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
)

func worksHandler(service *content.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filters, err := parseFilters(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_QUERY", err.Error(), requestID(r.Context()))
			return
		}
		page, err := service.ListWorks(r.Context(), filters)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error", requestID(r.Context()))
			return
		}
		writeData(w, http.StatusOK, page)
	}
}

func workDetailHandler(service *content.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		work, err := service.GetWork(r.Context(), r.PathValue("id"))
		if errors.Is(err, content.ErrRetired) {
			writeError(w, http.StatusGone, "WORK_RETIRED", "work is retired", requestID(r.Context()))
			return
		}
		if errors.Is(err, content.ErrNotFound) {
			writeError(w, http.StatusNotFound, "WORK_NOT_FOUND", "work was not found", requestID(r.Context()))
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error", requestID(r.Context()))
			return
		}
		writeData(w, http.StatusOK, work)
	}
}

func parseFilters(r *http.Request) (content.WorkFilters, error) {
	query := r.URL.Query()
	allowed := map[string]bool{"cursor": true, "limit": true, "query": true, "subject": true, "composition": true, "color": true, "light": true, "orientation": true}
	for key, values := range query {
		if !allowed[key] || len(values) != 1 {
			return content.WorkFilters{}, errors.New("unsupported or repeated query parameter")
		}
	}
	limit := 0
	if raw := query.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return content.WorkFilters{}, errors.New("limit must be a positive integer")
		}
		limit = parsed
	}
	return content.WorkFilters{Cursor: query.Get("cursor"), Limit: limit, Query: query.Get("query"), Subject: query.Get("subject"), Composition: query.Get("composition"), Color: query.Get("color"), Light: query.Get("light"), Orientation: query.Get("orientation")}, nil
}
