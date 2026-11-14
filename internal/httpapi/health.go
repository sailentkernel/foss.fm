package httpapi

import (
	"net/http"
	"net/url"
)

func (a api) health(w http.ResponseWriter, r *http.Request, _ url.Values) {
	if a.db.CheckReady(r.Context()) != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
	}{Status: "ok"})
}
