package httpapi

import (
	"net/http"
	"net/url"
)

type historyStatus struct {
	Revision    int64    `json:"data_revision"`
	Coverage    coverage `json:"coverage"`
	LastWriteAt *string  `json:"last_write_at"`
}

func (a api) historyStatus(w http.ResponseWriter, r *http.Request, _ url.Values) {
	status, err := a.db.LoadHistoryStatus(r.Context())
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, historyStatus{
		Revision: status.Revision, Coverage: wireCoverage(status.Coverage), LastWriteAt: nullableInstant(status.LastWriteAt),
	})
}
