package httpapi

import (
	"net/http"
	"net/url"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/accounts"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
	"github.com/sailentkernel/maloja-viewer/internal/store"
	"github.com/sailentkernel/maloja-viewer/internal/syncer"
)

type syncWindow struct {
	Kind      string `json:"kind"`
	FromDate  string `json:"from_date"`
	UntilDate string `json:"until_date"`
	Start     string `json:"start_at"`
	End       string `json:"end_at"`
}

type syncStatus struct {
	State           string      `json:"state"`
	SourceID        string      `json:"source_id"`
	Revision        int64       `json:"data_revision"`
	ImportStartAt   string      `json:"import_start_at"`
	Coverage        coverage    `json:"coverage"`
	BackfillPending bool        `json:"backfill_pending"`
	ManualQueued    bool        `json:"manual_queued"`
	ActiveWindow    *syncWindow `json:"active_window"`
	LastAttemptAt   *string     `json:"last_attempt_at"`
	LastSuccessAt   *string     `json:"last_success_at"`
	LastError       *apiError   `json:"last_error"`
	RetryAt         *string     `json:"retry_at"`
}

var syncMessages = map[string]string{
	"upstream_unavailable": "The listening source could not be reached or did not respond successfully from Viewer.",
	"upstream_not_ready":   "The source server is responding, but its database is not ready.",
	"upstream_auth":        "The source server rejected the configured authentication.",
	"upstream_contract":    "The source server returned an incompatible response.",
	"unstable_window":      "The listening history window did not settle.",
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
		Revision:        checkpoint.Revision,
		ManualQueued:    snapshot.ManualQueued,
		Coverage:        wireCoverage(checkpoint.Coverage),
		BackfillPending: checkpoint.Coverage.From == nil || *checkpoint.Coverage.From > checkpoint.ImportStartAt,
		LastAttemptAt:   nullableInstant(checkpoint.LastAttemptAt),
		LastSuccessAt:   nullableInstant(checkpoint.LastSuccessAt),
		RetryAt:         nullableInstant(snapshot.RetryAt),
	}
	if a.accounts != nil && a.source != nil && a.source.Sync != nil {
		manual, retry, err := a.accounts.Store.SyncSchedule(r.Context(), a.profile.ID)
		if err != nil {
			unavailable(w)
			return
		}
		status.ManualQueued = manual
		if retry > a.now().Unix() {
			status.RetryAt = nullableInstant(&retry)
		}
	}
	if a.source != nil {
		status.SourceID = a.source.ID
	}
	var code string
	if checkpoint.LastError != nil {
		code = *checkpoint.LastError
		status.State = "error"
	}
	if snapshot.State != "" && (snapshot.State != "idle" || code == "") {
		status.State = snapshot.State
	}
	window := snapshot.ActiveWindow
	if window == nil && status.State != "idle" {
		window = checkpoint.Pending
	}
	if window != nil {
		status.ActiveWindow = &syncWindow{window.Kind, window.From.Format(calendar.DateLayout),
			window.Until.Format(calendar.DateLayout), instant(window.Start), instant(window.End)}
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

func (a api) runSync(w http.ResponseWriter, r *http.Request, _ url.Values) {
	if !readJSON(w, r, 1024, &struct{}{}) {
		return
	}
	if a.source != nil && a.source.Sync == nil {
		writeError(w, http.StatusConflict, "file_history", "Add another file in Preferences to update imported history.")
		return
	}
	var accepted bool
	if a.accounts != nil {
		if !a.limit(w, r, accounts.Limit{Key: "sync:" + a.profile.ID, Window: time.Minute, Max: 8}) {
			return
		}
		var err error
		accepted, err = a.accounts.Store.QueueSync(r.Context(), a.profile.ID, a.now())
		if err != nil {
			unavailable(w)
			return
		}
		if accepted {
			a.accounts.Wake(false)
		}
	} else if a.source != nil {
		accepted = a.source.Sync.RequestSync()
	}
	if !accepted {
		writeError(w, http.StatusConflict, "sync_busy", "A sync is already queued, running, or waiting for the source server to allow a retry.")
		return
	}
	writeJSON(w, http.StatusAccepted, struct {
		Status string `json:"status"`
	}{"accepted"})
}
