package listenbrainz

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodeSubmissionBatchBoundary(t *testing.T) {
	const listen = `{"listened_at":1735689600,"track_metadata":{"artist_name":"Fixture Artist","track_name":"Fixture Track"}}`
	batch := strings.Repeat(listen+",", maxListens-1) + listen
	parse := func(payload string) (Submission, error) {
		return DecodeSubmission(json.NewDecoder(strings.NewReader(payload)))
	}
	// Field order is independent of the ListenBrainz type.
	valid := `{"payload":[` + batch + `],"listen_type":"import","extra":{}}`
	submission, err := parse(valid)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := submission.Listens(); err != nil || len(rows) != maxListens {
		t.Fatalf("decoded %d listens, want %d: %v", len(rows), maxListens, err)
	}
	for _, invalid := range []string{
		`{"listen_type":"import","payload":[` + batch + "," + listen + `]}`,
		valid + " {}",
		`{"listen_type":"import","payload":[` + listen + `],"payload":[` + listen + `]}`,
	} {
		if _, err := parse(invalid); err == nil {
			t.Fatal("invalid envelope was accepted")
		}
	}
}
