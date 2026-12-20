package content

import "context"

// Repository is the persistence boundary for public content reads.
type Repository interface {
	ListWorks(context.Context, WorkFilters) (CursorPage[WorkSummary], error)
	GetWork(context.Context, string) (WorkDetail, error)
	GetRecommendation(context.Context, string) (Recommendation, error)
	GetCurrentRecommendation(context.Context) (Recommendation, error)
}
