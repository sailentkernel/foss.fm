package httpapi

import (
	"net/http"
	"net/url"
)

func (a api) health(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var err error
	if a.accounts != nil {
		err = a.accounts.Store.Ready(r.Context())
	} else if a.viewer != nil {
		err = a.viewer.CheckReady(r.Context())
	} else {
		err = a.db.CheckReady(r.Context())
	}
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
	}{Status: "ok"})
}
