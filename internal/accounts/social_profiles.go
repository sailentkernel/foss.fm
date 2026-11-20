package accounts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

type ProfileSection string

const (
	ShareBio       ProfileSection = "bio"
	ShareAvatar    ProfileSection = "avatar"
	ShareFollowers ProfileSection = "followers"
	ShareFollowing ProfileSection = "following"
	ShareFriends   ProfileSection = "friends"
	ShareOverview  ProfileSection = "overview"
	ShareArtists   ProfileSection = "top_artists"
	ShareAlbums    ProfileSection = "top_albums"
	ShareTracks    ProfileSection = "top_tracks"
	ShareRecent    ProfileSection = "recent_listens"
	ShareActivity  ProfileSection = "activity"
)

var profileSections = []ProfileSection{
	ShareBio, ShareAvatar, ShareFollowers, ShareFollowing, ShareFriends,
	ShareOverview, ShareArtists, ShareAlbums, ShareTracks, ShareRecent, ShareActivity,
}

type ProfileVisibility struct {
	Public   bool             `json:"public"`
	Sections []ProfileSection `json:"sections"`
}

func (v ProfileVisibility) Shares(section ProfileSection) bool {
	return v.Public && slices.Contains(v.Sections, section)
}

var ErrProfileUnavailable = errors.New("profile unavailable")

func ValidProfileUsername(username string) bool { return usernamePattern.MatchString(username) }

func (s *Store) ProfileVisibility(ctx context.Context, id string) (ProfileVisibility, error) {
	var value ProfileVisibility
	var sections string
	err := s.db.QueryRowContext(ctx, `
		SELECT profile_public, profile_sections FROM accounts WHERE id = ? AND banned = 0`, id).
		Scan(&value.Public, &sections)
	if err != nil {
		return ProfileVisibility{}, err
	}
	err = json.Unmarshal([]byte(sections), &value.Sections)
	return value, err
}

func (s *Store) PutProfileVisibility(ctx context.Context, id string, value ProfileVisibility) (ProfileVisibility, error) {
	if value.Sections == nil || len(value.Sections) > len(profileSections) {
		return ProfileVisibility{}, ErrInvalid
	}
	for _, section := range value.Sections {
		if !slices.Contains(profileSections, section) {
			return ProfileVisibility{}, ErrInvalid
		}
	}
	sections := make([]ProfileSection, 0, len(value.Sections))
	for _, section := range profileSections {
		if slices.Contains(value.Sections, section) {
			sections = append(sections, section)
		}
	}
	if len(sections) != len(value.Sections) {
		return ProfileVisibility{}, ErrInvalid
	}
	encoded, err := json.Marshal(sections)
	if err != nil {
		return ProfileVisibility{}, err
	}
	value.Sections = sections
	err = s.db.QueryRowContext(ctx, `
		UPDATE accounts SET profile_public = ?, profile_sections = ? WHERE id = ? AND banned = 0
		RETURNING profile_public`, value.Public, string(encoded), id).Scan(&value.Public)
	return value, err
}

type SharedProfile struct {
	ID            string
	Username      string
	Bio           string
	AvatarVersion int64
	HasAvatar     bool
	Visibility    ProfileVisibility
	Following     bool
	FollowsYou    bool
}

func (s *Store) SharedProfile(ctx context.Context, username, viewerID string) (SharedProfile, error) {
	profile := SharedProfile{Visibility: ProfileVisibility{Public: true}}
	var sections string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, bio, avatar_version, avatar IS NOT NULL, profile_sections,
			EXISTS(SELECT 1 FROM profile_follows WHERE follower_id = ? AND followed_id = accounts.id),
			EXISTS(SELECT 1 FROM profile_follows WHERE follower_id = accounts.id AND followed_id = ?)
		FROM accounts WHERE username = ? AND profile_public = 1 AND banned = 0`, viewerID, viewerID, username).
		Scan(&profile.ID, &profile.Username, &profile.Bio, &profile.AvatarVersion, &profile.HasAvatar, &sections,
			&profile.Following, &profile.FollowsYou)
	if errors.Is(err, sql.ErrNoRows) {
		return SharedProfile{}, ErrProfileUnavailable
	}
	if err != nil {
		return SharedProfile{}, err
	}
	err = json.Unmarshal([]byte(sections), &profile.Visibility.Sections)
	return profile, err
}

func (s *Store) SharedAvatar(ctx context.Context, username string) ([]byte, string, error) {
	var data []byte
	var mediaType string
	err := s.db.QueryRowContext(ctx, `
		SELECT avatar, avatar_type FROM accounts
		WHERE username = ? AND banned = 0 AND profile_public = 1 AND avatar IS NOT NULL
			AND EXISTS (SELECT 1 FROM json_each(profile_sections) WHERE value = 'avatar')`, username).Scan(&data, &mediaType)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrProfileUnavailable
	}
	return data, mediaType, err
}

const profilesPageSize = 30

type ProfileEntry struct {
	Username string `json:"username"`
	Public   bool   `json:"public"`
}

type ProfilePage struct {
	Items     []ProfileEntry `json:"items"`
	NextAfter string         `json:"next_after,omitempty"`
}

func (s *Store) PublicProfiles(ctx context.Context, prefix, after string) (ProfilePage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT username, profile_public FROM accounts
		WHERE banned = 0 AND profile_public = 1 AND username > ? AND username >= ? AND username < ?
		ORDER BY username LIMIT ?`, after, prefix, prefix+"\x7f", profilesPageSize+1)
	if err != nil {
		return ProfilePage{}, err
	}
	return readProfilePage(rows)
}

func readProfilePage(rows *sql.Rows) (ProfilePage, error) {
	defer rows.Close()
	page := ProfilePage{Items: make([]ProfileEntry, 0, profilesPageSize)}
	for rows.Next() {
		var entry ProfileEntry
		if err := rows.Scan(&entry.Username, &entry.Public); err != nil {
			return ProfilePage{}, err
		}
		if len(page.Items) == profilesPageSize {
			page.NextAfter = page.Items[profilesPageSize-1].Username
			break
		}
		page.Items = append(page.Items, entry)
	}
	return page, rows.Err()
}

func (s *Store) ProfileConnections(ctx context.Context, username, viewerID string, kind ProfileSection, after string) (ProfilePage, error) {
	// Select the other account in an incoming or outgoing follow, then require the
	// reverse edge for friends. The SQL expressions are chosen from fixed strings.
	var other, target, mutual string
	switch kind {
	case ShareFollowers:
		other, target = "f.follower_id", "f.followed_id"
	case ShareFollowing, ShareFriends:
		other, target = "f.followed_id", "f.follower_id"
	default:
		return ProfilePage{}, ErrInvalid
	}
	if kind == ShareFriends {
		mutual = `AND EXISTS (SELECT 1 FROM profile_follows AS reverse
			WHERE reverse.follower_id = f.followed_id AND reverse.followed_id = f.follower_id)`
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ProfilePage{}, err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM accounts WHERE username = ? AND banned = 0 AND
			(id = ? OR (profile_public = 1 AND EXISTS (SELECT 1 FROM json_each(profile_sections) WHERE value = ?)))`,
		username, viewerID, kind).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ProfilePage{}, ErrProfileUnavailable
	}
	if err != nil {
		return ProfilePage{}, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT a.username, a.profile_public FROM profile_follows AS f
		JOIN accounts AS a ON a.id = `+other+`
		WHERE `+target+` = ? AND a.banned = 0 AND (a.profile_public = 1 OR ?)
			AND a.username > ? `+mutual+`
		ORDER BY a.username LIMIT ?`, id, id == viewerID, after, profilesPageSize+1)
	if err != nil {
		return ProfilePage{}, err
	}
	return readProfilePage(rows)
}

func (s *Store) SetFollowing(ctx context.Context, viewerID, username string, following bool) error {
	if !following {
		_, err := s.db.ExecContext(ctx, `
			DELETE FROM profile_follows WHERE follower_id = ?
				AND followed_id = (SELECT id FROM accounts WHERE username = ?)`, viewerID, username)
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var targetID string
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM accounts WHERE username = ? AND banned = 0 AND profile_public = 1`, username).Scan(&targetID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrProfileUnavailable
	}
	if err != nil {
		return err
	}
	if targetID == viewerID {
		return ErrInvalid
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO profile_follows (follower_id, followed_id)
		SELECT id, ? FROM accounts WHERE id = ? AND banned = 0
		ON CONFLICT DO NOTHING`, targetID, viewerID); err != nil {
		return err
	}
	return tx.Commit()
}
