package httpapi

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
)

func TestPublicProfileSharesOnlySelectedSections(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	_, h := accountHandler(t, &now)
	alex := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("alex"), nil, nil, 201))
	view := "/profiles/view?username=alex"
	avatar := "/profiles/avatar?username=alex&version=1"
	preferences := "/profiles/visibility"
	defaults := accountRequest(t, h, "GET", preferences, nil, alex, nil, 200)
	if defaults.Body.String() != "{\"public\":false,\"sections\":[]}\n" {
		t.Fatalf("default profile visibility: %s", defaults.Body)
	}
	accountRequest(t, h, "GET", preferences, nil, nil, nil, 401)
	accountRequest(t, h, "GET", view, nil, nil, nil, 404)
	accountRequest(t, h, "GET", view, nil, alex, nil, 404)
	accountRequest(t, h, "GET", avatar, nil, nil, nil, 404)
	accountRequest(t, h, "PUT", preferences, map[string]any{"public": true, "sections": []string{"private_history"}}, alex, nil, 400)
	accountRequest(t, h, "PUT", preferences, map[string]any{"public": true}, alex, nil, 400)

	accountRequest(t, h, "PUT", "/auth/profile", map[string]string{"bio": "Synthetic profile bio"}, alex, nil, 200)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	accountRequest(t, h, "PUT", "/auth/avatar", map[string][]byte{"image_base64": picture.Bytes()}, alex, nil, 200)
	token := issueListenBrainzToken(t, h, alex)
	listenBrainzRequest(t, h, "POST", "/1/submit-listens", token,
		listenSubmission("single", navidromeListen(now.Unix()-60, "Synthetic Profile Track", nil)), 200)

	accountRequest(t, h, "PUT", preferences, accounts.ProfileVisibility{Public: true, Sections: []accounts.ProfileSection{}}, alex, nil, 200)
	identity := accountRequest(t, h, "GET", view, nil, nil, nil, 200)
	if identity.Body.String() != "{\"username\":\"alex\",\"connections\":[]}\n" {
		t.Fatalf("unselected fields exposed: %s", identity.Body)
	}
	accountRequest(t, h, "GET", avatar, nil, nil, nil, 404)

	selected := accounts.ProfileVisibility{Public: true, Sections: []accounts.ProfileSection{
		accounts.ShareBio, accounts.ShareAvatar, accounts.ShareOverview, accounts.ShareRecent, accounts.ShareAlbums, accounts.ShareActivity,
	}}
	accountRequest(t, h, "PUT", preferences, selected, alex, nil, 200)
	header := decode[publicProfile](t, accountRequest(t, h, "GET", view+"&view=profile", nil, nil, nil, 200))
	if !header.HasListening || header.Bio == nil || header.Overview != nil || header.Recent != nil {
		t.Fatalf("header unexpectedly included listening data: %+v", header)
	}
	shared := accountRequest(t, h, "GET", view+"&view=listening", nil, nil, nil, 200)
	var result publicProfile
	if err := json.Unmarshal(shared.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Bio == nil || *result.Bio != "Synthetic profile bio" || result.AvatarVersion == nil ||
		result.Overview == nil || result.Overview.Plays != 1 || result.Recent == nil || len(*result.Recent) != 1 ||
		(*result.Recent)[0].Title != "Synthetic Profile Track" || result.Albums == nil || len(*result.Albums) != 1 ||
		result.Activity == nil || len(*result.Activity) != 30 || result.Artists != nil || result.Tracks != nil {
		t.Fatalf("incorrect shared fields: %s", shared.Body)
	}
	for _, secret := range []string{token, "listen_id", "release_mbid", "source_id", "relationship"} {
		if strings.Contains(shared.Body.String(), secret) {
			t.Fatalf("public profile exposed %q", secret)
		}
	}
	image := accountRequest(t, h, "GET", avatar, nil, nil, nil, 200)
	if got := image.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("avatar content type: %s", got)
	}

	selected.Public = false
	accountRequest(t, h, "PUT", preferences, selected, alex, nil, 200)
	accountRequest(t, h, "GET", view, nil, nil, nil, 404)
	accountRequest(t, h, "GET", avatar, nil, nil, nil, 404)
}

func TestProfileFollowsAndMutualFriendsRespectPrivacy(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	app, h := accountHandler(t, &now)
	alex := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("alex"), nil, nil, 201))
	sam := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("sam"), nil, nil, 201))
	casey := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("casey"), nil, nil, 201))
	visibility := "/profiles/visibility"
	follow := func(actor *http.Cookie, name string, following bool, status int) {
		t.Helper()
		accountRequest(t, h, "PUT", "/profiles/follow", map[string]any{"username": name, "following": following}, actor, nil, status)
	}
	list := func(path string, actor *http.Cookie, usernames ...string) {
		t.Helper()
		response := accountRequest(t, h, "GET", path, nil, actor, nil, 200)
		var page accounts.ProfilePage
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != len(usernames) {
			t.Fatalf("%s: items = %+v, want %v", path, page.Items, usernames)
		}
		for i, username := range usernames {
			if page.Items[i].Username != username {
				t.Fatalf("%s: items = %+v, want %v", path, page.Items, usernames)
			}
		}
	}
	accountRequest(t, h, "GET", "/profiles/directory", nil, nil, nil, 401)
	accountRequest(t, h, "GET", "/profiles/network?kind=friends", nil, nil, nil, 401)
	list("/profiles/directory", alex)
	follow(alex, "sam", true, 404)
	accountRequest(t, h, "PUT", visibility, accounts.ProfileVisibility{Public: true, Sections: []accounts.ProfileSection{
		accounts.ShareFollowers, accounts.ShareFriends,
	}}, alex, nil, 200)
	accountRequest(t, h, "PUT", visibility, accounts.ProfileVisibility{Public: true, Sections: []accounts.ProfileSection{}}, sam, nil, 200)
	list("/profiles/directory", alex, "alex", "sam")
	list("/profiles/directory?prefix=A", alex, "alex")
	list("/profiles/directory?after=alex", alex, "sam")
	follow(nil, "sam", true, 401)
	follow(alex, "alex", true, 400)
	follow(alex, "sam", true, 204)
	follow(alex, "sam", true, 204)
	list("/profiles/network?kind=following", alex, "sam")
	list("/profiles/network?kind=friends", alex)
	follow(sam, "alex", true, 204)
	follow(casey, "alex", true, 204)
	both := accountRequest(t, h, "GET", "/profiles/view?username=alex", nil, sam, nil, 200)
	if !strings.Contains(both.Body.String(), "\"relationship\":{\"following\":true,\"follows_you\":true}") {
		t.Fatalf("mutual follows missing: %s", both.Body)
	}
	list("/profiles/network?kind=followers", alex, "casey", "sam")
	list("/profiles/network?kind=friends", alex, "sam")
	list("/profiles/connections?username=alex&kind=followers", nil, "sam")
	list("/profiles/connections?username=alex&kind=friends", nil, "sam")
	accountRequest(t, h, "GET", "/profiles/connections?username=alex&kind=following", nil, alex, nil, 404)
	accountRequest(t, h, "PUT", visibility, accounts.ProfileVisibility{Public: false, Sections: []accounts.ProfileSection{}}, sam, nil, 200)
	list("/profiles/directory", alex, "alex")
	list("/profiles/connections?username=alex&kind=followers", nil)
	list("/profiles/network?kind=friends", alex, "sam")
	follow(alex, "sam", false, 204)
	list("/profiles/network?kind=friends", alex)
	if _, err := app.Store.SetBan(t.Context(), "fixture-admin", "alex", true, now); err != nil {
		t.Fatal(err)
	}
	accountRequest(t, h, "GET", "/profiles/view?username=alex", nil, nil, nil, 404)
	accountRequest(t, h, "GET", "/profiles/connections?username=alex&kind=followers", nil, nil, nil, 404)
	list("/profiles/directory", casey)
}
