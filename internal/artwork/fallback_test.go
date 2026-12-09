package artwork

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func TestOptionalAlbumProvidersReuseArtistCatalogs(t *testing.T) {
	var calls []string
	const secondGroup = "0a000000-0000-4000-8000-000000000006"
	audioSearch := "www.theaudiodb.com/api/v1/json/123/searchalbum.php"
	fanartSearch := "webservice.fanart.tv/v3.2/music/" + artistID
	audioImage := "r2.theaudiodb.com/images/media/album/thumb/first.jpg"
	fanartImage := "assets.fanart.tv/bigpreview/music/explicit/albumcover/second.jpg"
	p := mockProviders(t, map[string]mockReply{
		audioSearch: jsonReply(map[string]any{"album": []audioAlbum{
			{ID: "123", Title: "Folded Maps", Artist: "Glass Harbor", ArtistID: artistID, GroupID: groupID, Thumb: "https://" + audioImage},
			{ID: "456", Title: "Red Tapes", Artist: "Glass Harbor", ArtistID: artistID, GroupID: secondGroup},
			{ID: "789", Title: "Again", Artist: "Glass Harbor", ArtistID: artistID, GroupID: groupID},
		}}),
		audioImage: pngReply(t),
		fanartSearch: jsonReply(map[string]any{"mbid_id": artistID, "albums": []map[string]any{
			{"release_group_id": secondGroup, "albumcover": []fanartCover{{URL: strings.Replace("https://"+fanartImage, "bigpreview", "fanart", 1)}}},
			{"release_group_id": groupID, "albumcover": []fanartCover{{URL: strings.Replace("https://"+fanartImage, "bigpreview", "fanart", 1)}}},
		}}),
		fanartImage: pngReply(t),
	}, &calls)
	p.audioDBKey, p.fanartKey = "123", "test-project-key"
	p.audioDB.minGap = 0
	item := store.ArtworkSubject{Kind: "album", Credits: []string{"Glass Harbor"}}
	for _, name := range []string{"Folded Maps", "Red Tapes", "Again"} {
		item.Name = name
		if image, err := p.Resolve(t.Context(), item); err != nil || image.Image == nil {
			t.Fatalf("backup lookup for %q: %v, %v", name, image, err)
		}
	}
	if !reflect.DeepEqual(calls, []string{audioSearch, audioImage, fanartSearch, fanartImage, fanartImage}) {
		t.Fatalf("artist catalogs fetched multiple times: %v", calls)
	}
}
