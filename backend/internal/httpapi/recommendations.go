package httpapi

import (
	"errors"
	"net/http"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
)

func currentRecommendationHandler(service *content.Service, imageURL imageURLFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		recommendation, err := service.GetCurrentRecommendation(r.Context())
		writeRecommendation(w, r, recommendation, err, imageURL)
	}
}

func recommendationHandler(service *content.Service, imageURL imageURLFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		recommendation, err := service.GetRecommendation(r.Context(), r.PathValue("date"))
		writeRecommendation(w, r, recommendation, err, imageURL)
	}
}

func writeRecommendation(w http.ResponseWriter, r *http.Request, recommendation content.Recommendation, err error, imageURL imageURLFunc) {
	if errors.Is(err, content.ErrInvalidDate) {
		writeError(w, http.StatusBadRequest, "INVALID_DATE", "date must use YYYY-MM-DD", requestID(r.Context()))
		return
	}
	if errors.Is(err, content.ErrRecommendationUnavailable) {
		writeError(w, http.StatusNotFound, "RECOMMENDATION_UNAVAILABLE", "recommendation is unavailable", requestID(r.Context()))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error", requestID(r.Context()))
		return
	}
	if imageURL != nil {
		for index := range recommendation.Items {
			recommendation.Items[index].Work.Image.URL = imageURL(recommendation.Items[index].Work.ID)
		}
	}
	writeData(w, http.StatusOK, recommendation)
}
