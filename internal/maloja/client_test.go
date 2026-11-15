package maloja

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClientPreservesPrefixCredentialsAndBounds(t *testing.T) {
	base, err := url.Parse("https://fixture.test/nested%2Fprefix/")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(base, "fixture-user", "fixture-secret")
	calls := 0
	client.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.EscapedPath() != "/nested%2Fprefix/apis/mlj_1/scrobbles" ||
			req.URL.RawQuery != "from=2026%2F02%2F11&page=0&perpage=100&reverse=yes&until=2026%2F02%2F12" {
			t.Fatalf("unexpected request %s", req.URL)
		}
		user, pass, ok := req.BasicAuth()
		if !ok || user != "fixture-user" || pass != "fixture-secret" {
			t.Fatal("missing synthetic Basic authentication")
		}
		return &http.Response{
			StatusCode: 302, Header: http.Header{"Location": {"https://redirect.test/login"}},
			Body: io.NopCloser(strings.NewReader("redirect")),
		}, nil
	})
	from := time.Date(2026, time.February, 11, 0, 0, 0, 0, time.UTC)
	_, err = client.ScrobblesPage(t.Context(), from, from.AddDate(0, 0, 1), 0, 100)
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != "upstream_contract" || calls != 1 {
		t.Fatalf("redirect handling made %d requests and returned %v", calls, err)
	}
}

func TestClientRejectsInvalidEnvelopes(t *testing.T) {
	base, _ := url.Parse("http://fixture.test")
	client := NewClient(base, "", "")
	for _, test := range []struct {
		status            int
		body, retry, want string
	}{
		{200, `{"status":"ok","list":[],"pagination":{"page":0,"perpage":100}}`, "", ""},
		{200, `{"status":"error","list":[],"pagination":{"page":0,"perpage":100}}`, "", "upstream_contract"},
		{200, `{"status":"ok","list":null,"pagination":{"page":0,"perpage":100}}`, "", "upstream_contract"},
		{200, `{"status":"ok","list":[],"pagination":{"page":1,"perpage":100}}`, "", "upstream_contract"},
		{200, `{"status":"ok","list":[{"duration":0.5}],"pagination":{"page":0,"perpage":100}}`, "", "upstream_contract"},
		{200, `{"status":"ok","list":[],"pagination":{"page":0,"perpage":100}}{}`, "", "upstream_contract"},
		{200, strings.Repeat(" ", maxBody+1), "", "upstream_contract"},
		{401, "sensitive proxy response", "", "upstream_auth"},
		{503, "sensitive upstream response", "90", "upstream_unavailable"},
	} {
		client.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: test.status, Header: http.Header{"Retry-After": {test.retry}},
				Body: io.NopCloser(strings.NewReader(test.body)),
			}, nil
		})
		_, err := client.ScrobblesPage(t.Context(), time.Time{}, time.Time{}, 0, 100)
		if test.want == "" && err == nil {
			continue
		}
		var failure *Error
		if !errors.As(err, &failure) || failure.Code != test.want {
			t.Fatalf("unexpected error %v, want %s", err, test.want)
		}
		if test.retry != "" && failure.RetryAfter != 90*time.Second {
			t.Fatalf("unexpected retry delay %s", failure.RetryAfter)
		}
	}
}

func TestArtworkFollowsOnlyImagePathsOnTheMalojaOrigin(t *testing.T) {
	base, _ := url.Parse("https://fixture.test/nested")
	client := NewClient(base, "fixture-user", "fixture-secret")
	for _, location := range []string{"https://fixture.test/cacheimages/fixture.jpg", "https://other.test/cacheimages/fixture.jpg", "/apis/mlj_1/irrelevant"} {
		var requests []string
		client.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
			requests = append(requests, req.URL.String())
			if req.URL.Host != base.Host || req.Header.Get("Authorization") == "" {
				t.Fatalf("unexpected artwork request %s", req.URL)
			}
			reply := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("pixels"))}
			if len(requests) == 1 {
				reply.StatusCode = 307
				reply.Header = http.Header{"Location": {location}}
			}
			return reply, nil
		})
		data, err := client.ArtworkImage(t.Context(), "/image?artist_id=12", "artist", 128)
		if err != nil || requests[0] != "https://fixture.test/nested/image?artist_id=12" {
			t.Fatalf("unexpected artwork lookup: %v, %v", requests, err)
		}
		if strings.HasPrefix(location, "https://fixture.test/") {
			if string(data) != "pixels" || len(requests) != 2 || requests[1] != "https://fixture.test/nested/cacheimages/fixture.jpg" {
				t.Fatalf("image did not follow same-origin redirect: %v, %q", requests, data)
			}
		} else if len(requests) != 1 || data != nil {
			t.Fatalf("artwork followed an unapproved redirect: %v", requests)
		}
	}
}
