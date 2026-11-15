package maloja

import "encoding/json"

type ServerInfo struct {
	Version  string `json:"versionstring"`
	DBStatus struct {
		Healthy  *bool `json:"healthy"`
		Complete *bool `json:"complete"`
	} `json:"db_status"`
}

type Page struct {
	Status     string     `json:"status"`
	List       []Scrobble `json:"list"`
	Pagination struct {
		Page    *int `json:"page"`
		PerPage *int `json:"perpage"`
	} `json:"pagination"`
}

type Scrobble struct {
	Time     *int64 `json:"time"`
	Track    Track  `json:"track"`
	Duration *int64 `json:"duration"`
}

type Track struct {
	Title   string          `json:"title"`
	Length  json.RawMessage `json:"length"`
	Artists []*string       `json:"artists"`
	Album   *Album          `json:"album"`
}

type Album struct {
	Title         string          `json:"albumtitle"`
	Artists       json.RawMessage `json:"artists"`
	MusicBrainzID json.RawMessage `json:"musicbrainz_release_id"`
}
