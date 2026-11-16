package maloja

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const maxBody = 8 << 20

type Error struct {
	Code       string
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code }

type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type Client struct {
	base     url.URL
	user     string
	password string
	http     *http.Client
}

func NewClient(base *url.URL, user, password string) *Client {
	return NewClientWithTransport(base, user, password, nil)
}

func NewClientWithTransport(base *url.URL, user, password string, transport http.RoundTripper) *Client {
	return &Client{
		base: *base, user: user, password: password,
		http: &http.Client{
			Timeout:   10 * time.Second,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) ServerInfo(ctx context.Context) (ServerInfo, error) {
	var info ServerInfo
	if err := c.read(ctx, "serverinfo", nil, &info); err != nil {
		return info, err
	}
	if strings.TrimSpace(info.Version) == "" || info.DBStatus.Healthy == nil || info.DBStatus.Complete == nil {
		return info, &Error{Code: "upstream_contract"}
	}
	if !*info.DBStatus.Healthy || !*info.DBStatus.Complete {
		return info, &Error{Code: "upstream_not_ready"}
	}
	return info, nil
}

// ScrobblesPage takes inclusive civil dates represented as calendar values.
func (c *Client) ScrobblesPage(ctx context.Context, from, until time.Time, page, perPage int) (Page, error) {
	return c.scrobblesPage(ctx, url.Values{
		"from": {from.Format("2006/01/02")}, "until": {until.Format("2006/01/02")},
	}, page, perPage)
}

func (c *Client) LatestPage(ctx context.Context) (Page, error) {
	return c.scrobblesPage(ctx, url.Values{}, 0, 1)
}

// EarliestPage requests the oldest source play without downloading history.
func (c *Client) EarliestPage(ctx context.Context) (Page, error) {
	return c.scrobblesPage(ctx, url.Values{"reverse": {"no"}}, 0, 1)
}

func (c *Client) Tracks(ctx context.Context) ([]Track, error) {
	var result struct {
		Status string
		List   []Track
	}
	if err := c.read(ctx, "tracks", nil, &result); err != nil {
		return nil, err
	}
	if result.Status != "ok" || result.List == nil {
		return nil, &Error{Code: "upstream_contract"}
	}
	return result.List, nil
}

func (c *Client) scrobblesPage(ctx context.Context, query url.Values, page, perPage int) (Page, error) {
	query.Set("page", strconv.Itoa(page))
	query.Set("perpage", strconv.Itoa(perPage))
	if !query.Has("reverse") {
		query.Set("reverse", "yes")
	}
	var result Page
	if err := c.read(ctx, "scrobbles", query, &result); err != nil {
		return result, err
	}
	if result.Status != "ok" || result.List == nil || len(result.List) > perPage ||
		result.Pagination.Page == nil || *result.Pagination.Page != page ||
		result.Pagination.PerPage == nil || *result.Pagination.PerPage != perPage {
		return result, &Error{Code: "upstream_contract"}
	}
	return result, nil
}

func (c *Client) read(ctx context.Context, route string, query url.Values, result any) error {
	endpoint := c.base
	suffix := "/apis/mlj_1/" + route
	endpoint.RawPath = strings.TrimRight(endpoint.EscapedPath(), "/") + suffix
	endpoint.Path, _ = url.PathUnescape(endpoint.RawPath)
	endpoint.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return &Error{Code: "upstream_contract"}
	}
	req.Header.Set("Accept", "application/json")
	if c.user != "" && endpoint.Scheme == "https" {
		req.SetBasicAuth(c.user, c.password)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &Error{Code: "upstream_unavailable"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return &Error{Code: "upstream_auth"}
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return &Error{Code: "upstream_unavailable", RetryAfter: retryAfter(resp.Header.Get("Retry-After"), time.Now())}
	case resp.StatusCode != http.StatusOK:
		return &Error{Code: "upstream_contract"}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return &Error{Code: "upstream_unavailable"}
	}
	if len(body) > maxBody || !utf8.Valid(body) || json.Unmarshal(body, result) != nil {
		return &Error{Code: "upstream_contract"}
	}
	return nil
}

func retryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 64); err == nil {
		const maxSeconds = uint64((1<<63 - 1) / time.Second)
		return time.Duration(min(seconds, maxSeconds)) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, date.Sub(now))
	}
	return 0
}
