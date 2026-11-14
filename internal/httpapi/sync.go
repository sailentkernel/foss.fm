package httpapi

import (
	"net/http"
	"net/url"

	"github.com/sailentkernel/maloja-viewer/internal/store"
	"github.com/sailentkernel/maloja-viewer/internal/syncer"
)

type syncWindow struct {
	Start string `json:"start_at"`
	End   string `json:"end_at"`
}

type syncStatus struct {
	State           string      `json:"state"`
	ImportStartAt   string      `json:"import_start_at"`
	Coverage        coverage    `json:"coverage"`
	BackfillPending bool        `json:"backfill_pending"`
	ActiveWindow    *syncWindow `json:"active_window"`
	LastAttemptAt   *string     `json:"last_attempt_at"`
	LastSuccessAt   *string     `json:"last_success_at"`
	LastError       *apiError   `json:"last_error"`
}

var syncMessages = map[string]string{
	"upstream_unavailable": "The Maloja history request failed.",
	"upstream_auth":        "Maloja rejected the configured authentication.",
	"upstream_contract":    "Maloja returned an incompatible response.",
	"unstable_window":      "The Maloja history window did not settle.",
	"store_unavailable":    "The local history store is unavailable.",
}

func (a api) syncStatus(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var checkpoint store.Checkpoint
	var snapshot syncer.Snapshot
	var err error
	if a.worker != nil {
		checkpoint, snapshot, err = a.worker.ReadStatus(r.Context())
	} else {
		checkpoint, err = a.db.LoadSyncCheckpoint(r.Context())
	}
	if err != nil {
		unavailable(w)
		return
	}
	status := syncStatus{
		State: "idle", ImportStartAt: instant(checkpoint.ImportStartAt),
		Coverage:        wireCoverage(checkpoint.Coverage),
		BackfillPending: checkpoint.Coverage.From == nil || *checkpoint.Coverage.From > checkpoint.ImportStartAt,
		LastAttemptAt:   nullableInstant(checkpoint.LastAttemptAt),
		LastSuccessAt:   nullableInstant(checkpoint.LastSuccessAt),
	}
	var code string
	if checkpoint.LastError != nil {
		code = *checkpoint.LastError
		status.State = "error"
	}
	if snapshot.State != "" && (snapshot.State != "idle" || code == "") {
		status.State = snapshot.State
	}
	if window := snapshot.ActiveWindow; window != nil && snapshot.State == "syncing" {
		status.ActiveWindow = &syncWindow{Start: instant(window.Start), End: instant(window.End)}
	}
	if snapshot.LastAttemptAt != nil {
		status.LastAttemptAt = nullableInstant(snapshot.LastAttemptAt)
	}
	if snapshot.ErrorCode != "" {
		code = snapshot.ErrorCode
	}
	if message, ok := syncMessages[code]; ok {
		status.LastError = &apiError{Code: code, Message: message}
	}
	writeJSON(w, http.StatusOK, status)
}
