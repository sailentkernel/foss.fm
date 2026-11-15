package maloja

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

type ArtworkSearch struct {
	Artists []struct {
		Artist string
		Image  string
	}
	Albums []struct {
		Album Album
		Image string
	}
}

func (c *Client) SearchArtwork(ctx context.Context, name string) (ArtworkSearch, error) {
	var result ArtworkSearch
	err := c.read(ctx, "search", url.Values{"query": {name}, "max": {"50"}}, &result)
	return result, err
}

var ErrArtworkPending = errors.New("Maloja is still resolving the image")

// ArtworkImage accepts only Maloja's image paths and follows only image
// redirects on the configured origin. Authentication never crosses origins.
func (c *Client) ArtworkImage(ctx context.Context, raw, kind string, limit int64) ([]byte, error) {
	for range 4 {
		endpoint := c.artworkURL(raw, kind)
		if endpoint == nil {
			return nil, nil
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("Accept", "image/jpeg, image/png")
		if c.user != "" && endpoint.Scheme == "https" {
			request.SetBasicAuth(c.user, c.password)
		}
		response, err := c.http.Do(request)
		if err != nil {
			return nil, err
		}
		switch response.StatusCode {
		case http.StatusOK:
			data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
			response.Body.Close()
			if err != nil || int64(len(data)) > limit {
				return nil, err
			}
			return data, nil
		case http.StatusMovedPermanently, http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
			raw = response.Header.Get("Location")
			response.Body.Close()
		default:
			response.Body.Close()
			if response.StatusCode == http.StatusAccepted || response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500 {
				return nil, ErrArtworkPending
			}
			return nil, nil
		}
	}
	return nil, nil
}

func (c *Client) artworkURL(raw, kind string) *url.URL {
	link, err := url.Parse(raw)
	if err != nil || link.User != nil || link.Fragment != "" || link.Opaque != "" ||
		(link.Host != "" && (link.Host != c.base.Host || link.Scheme != "" && link.Scheme != c.base.Scheme)) ||
		(link.Host == "" && link.Scheme != "") {
		return nil
	}
	prefix := strings.TrimRight(c.base.Path, "/")
	localPath := strings.TrimPrefix(link.Path, prefix+"/")
	if localPath != link.Path {
		localPath = "/" + localPath
	}
	if path.Clean(localPath) != localPath || strings.ContainsAny(localPath, "\\%") {
		return nil
	}
	switch {
	case localPath == "/image":
		query, err := url.ParseQuery(link.RawQuery)
		key := kind + "_id"
		id, parseErr := strconv.ParseUint(query.Get(key), 10, 64)
		if err != nil || len(query) != 1 || len(query[key]) != 1 || parseErr != nil || id == 0 {
			return nil
		}
	case strings.HasPrefix(localPath, "/images/"), strings.HasPrefix(localPath, "/cacheimages/"):
		if link.RawQuery != "" {
			return nil
		}
	default:
		return nil
	}
	return &url.URL{Scheme: c.base.Scheme, Host: c.base.Host, Path: prefix + localPath, RawQuery: link.RawQuery}
}
