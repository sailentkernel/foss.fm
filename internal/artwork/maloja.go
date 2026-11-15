package artwork

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/store"
)

type sourceResolver struct {
	maloja    *maloja.Client
	providers *Providers
}

func (r sourceResolver) Resolve(ctx context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
	var sourceErr error
	// An explicit MusicBrainz pin, or an ID from the scrobble, takes precedence.
	if item.MBID == "" {
		result, err := r.fromMaloja(ctx, item)
		if result.Image != nil {
			return result, nil
		}
		sourceErr = err
	}
	result, err := r.providers.Resolve(ctx, item)
	if err != nil || result.Image != nil {
		return result, err
	}
	return result, sourceErr
}

func (r sourceResolver) fromMaloja(ctx context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
	results, err := r.maloja.SearchArtwork(ctx, item.Name)
	if err != nil {
		return store.ArtworkResult{}, nil // Search is optional on older Maloja servers.
	}
	var matches []string
	if item.Kind == "artist" {
		for _, row := range results.Artists {
			if sameName(row.Artist, item.Name) {
				matches = append(matches, row.Image)
			}
		}
	} else {
		for _, row := range results.Albums {
			var credits []string
			if sameName(row.Album.Title, item.Name) && json.Unmarshal(row.Album.Artists, &credits) == nil &&
				slices.Equal(normalizedCredits(credits), normalizedCredits(item.Credits)) {
				matches = append(matches, row.Image)
			}
		}
	}
	if len(matches) != 1 || matches[0] == "" {
		return store.ArtworkResult{}, nil
	}
	image, err := r.maloja.ArtworkImage(ctx, matches[0], item.Kind, MaxImage)
	if err != nil {
		return store.ArtworkResult{}, err
	}
	if mime := ImageMIME(image); mime != "" {
		return store.ArtworkResult{Image: image, MIME: mime}, nil
	}
	return store.ArtworkResult{}, nil
}

func normalizedCredits(credits []string) []string {
	result := make([]string, 0, len(credits))
	for _, credit := range credits {
		if name := store.ArtworkName(credit); name != "" {
			result = append(result, name)
		}
	}
	slices.Sort(result)
	return slices.Compact(result)
}
