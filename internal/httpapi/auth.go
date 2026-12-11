package httpapi

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/ldapauth"
)

type ldapAuthenticator interface {
	Authenticate(context.Context, string, string) ([]byte, error)
	CheckAccess(context.Context, []byte) error
}

var errLDAPUnavailable = errors.New("LDAP sign-in unavailable")

func (a api) cookieName() string {
	if a.protection.origin != nil {
		return "__Host-viewer_session"
	}
	return "viewer_session"
}

func (a api) token(r *http.Request) string {
	cookie, err := r.Cookie(a.cookieName())
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (a api) sessionCookie(w http.ResponseWriter, token string, now time.Time) {
	cookie := &http.Cookie{Name: a.cookieName(), Value: token, Path: "/", HttpOnly: true,
		Secure: a.protection.origin != nil, SameSite: http.SameSiteLaxMode,
		MaxAge: int(accounts.SessionLifetime / time.Second), Expires: now.Add(accounts.SessionLifetime)}
	if token == "" {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(1, 0)
	}
	http.SetCookie(w, cookie)
}

func (a api) checkDirectory(ctx context.Context, profile accounts.Profile) error {
	if len(profile.LDAPCheckID) == 0 {
		return nil
	}
	if a.directory == nil {
		return errLDAPUnavailable
	}
	select {
	case a.protection.ldapChecks <- struct{}{}:
		defer func() { <-a.protection.ldapChecks }()
	default:
		return errLDAPUnavailable
	}
	err := a.directory.CheckAccess(ctx, profile.LDAPCheckID)
	if errors.Is(err, ldapauth.ErrInvalidCredentials) {
		if err := a.accounts.Store.RevokeLDAPAccess(ctx, profile); err != nil {
			return err
		}
		return accounts.ErrSession
	}
	if err != nil {
		return errLDAPUnavailable
	}
	return nil
}

func (a api) session(r *http.Request) (accounts.Profile, error) {
	profile, err := a.accounts.Store.Session(r.Context(), a.token(r), a.now())
	if err != nil {
		return accounts.Profile{}, err
	}
	if err := a.checkDirectory(r.Context(), profile); err != nil {
		return accounts.Profile{}, err
	}
	return profile, nil
}

func (a api) authenticate(w http.ResponseWriter, r *http.Request) (accounts.Profile, bool) {
	profile, err := a.session(r)
	if errors.Is(err, accounts.ErrSession) || (err == nil && r.Header.Get("X-Viewer-Account") != "" &&
		r.Header.Get("X-Viewer-Account") != profile.Username) {
		writeError(w, http.StatusUnauthorized, "sign_in_required", "Sign in to continue.")
		return accounts.Profile{}, false
	}
	if errors.Is(err, errLDAPUnavailable) {
		writeError(w, http.StatusServiceUnavailable, "ldap_unavailable", "LDAP access verification is temporarily unavailable.")
		return accounts.Profile{}, false
	}
	if err != nil {
		unavailable(w)
		return accounts.Profile{}, false
	}
	return profile, true
}

func (a api) limit(w http.ResponseWriter, r *http.Request, limits ...accounts.Limit) bool {
	delay, err := a.accounts.Store.Take(r.Context(), a.now(), limits...)
	if err != nil {
		unavailable(w)
		return false
	}
	if delay > 0 {
		w.Header().Set("Retry-After", strconv.FormatInt(int64(delay/time.Second), 10))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Too many attempts. Try again later.")
		return false
	}
	return true
}

func (a api) credentials(w http.ResponseWriter, r *http.Request, register bool) {
	ip := a.protection.clientIP(r)
	client := ip.String()
	if ip.Is6() {
		client = netip.PrefixFrom(ip, 64).Masked().String()
	}
	prefix, perClient, global := "login:", 30, 600
	if register {
		prefix, perClient, global = "register:", 5, 180
	}
	if !a.limit(w, r, accounts.Limit{Key: prefix + "global", Window: time.Minute, Max: global},
		accounts.Limit{Key: prefix + "ip:" + client, Window: 15 * time.Minute, Max: perClient}) {
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, 4096, &input) {
		return
	}
	username := accounts.NormalizeUsername(input.Username)
	now := a.now()
	var profile accounts.Profile
	var token string
	var err error
	if register {
		profile, token, err = a.accounts.Store.Register(r.Context(), username, input.Password, a.token(r), now)
	} else {
		if len(username) > 32 {
			username = ""
		}
		if !a.limit(w, r, accounts.Limit{Key: "login:name:" + username, Window: 5 * time.Minute, Max: 12}) {
			return
		}
		profile, token, err = a.signIn(r.Context(), username, input.Password, a.token(r), now)
	}
	switch {
	case err == nil:
		setRequestActor(w, profile.Username)
		status := http.StatusOK
		if register {
			status = http.StatusCreated
		}
		a.sessionCookie(w, token, now)
		writeJSON(w, status, profile)
	case errors.Is(err, accounts.ErrClosed):
		writeError(w, http.StatusForbidden, "registration_closed", "New accounts are currently closed. Existing accounts can still sign in.")
	case errors.Is(err, accounts.ErrTaken):
		writeError(w, http.StatusConflict, "username_unavailable", "Choose a different username.")
	case errors.Is(err, accounts.ErrInvalid):
		if register {
			invalidQuery(w, "Use a 3–32 character username with letters, numbers, dots, underscores or hyphens, starting with a letter or number. Use a password of at least 8 characters and at most 512 bytes.")
		} else {
			writeError(w, http.StatusUnauthorized, "invalid_credentials", "The username or password is incorrect.")
		}
	case errors.Is(err, accounts.ErrBusy):
		w.Header().Set("Retry-After", "2")
		writeError(w, http.StatusServiceUnavailable, "busy", "foss.fm is busy. Try again in a moment.")
	case errors.Is(err, errLDAPUnavailable):
		writeError(w, http.StatusServiceUnavailable, "ldap_unavailable", "LDAP sign-in is temporarily unavailable.")
	default:
		unavailable(w)
	}
}

func (a api) signIn(ctx context.Context, username, password, oldToken string, now time.Time) (accounts.Profile, string, error) {
	store := a.accounts.Store
	if a.directory == nil {
		return store.Login(ctx, username, password, oldToken, now)
	}
	if !accounts.ValidUsername(username) || len(password) > 512 {
		return accounts.Profile{}, "", accounts.ErrInvalid
	}
	local, err := store.UsesLocalLogin(ctx, username)
	if err != nil {
		return accounts.Profile{}, "", err
	}
	if local {
		return store.Login(ctx, username, password, oldToken, now)
	}
	id, err := a.directory.Authenticate(ctx, username, password)
	if errors.Is(err, ldapauth.ErrInvalidCredentials) {
		return accounts.Profile{}, "", accounts.ErrInvalid
	}
	if err != nil {
		return accounts.Profile{}, "", errLDAPUnavailable
	}
	return store.LoginLDAP(ctx, username, id, oldToken, now)
}

func (a api) login(w http.ResponseWriter, r *http.Request, _ url.Values) {
	a.credentials(w, r, false)
}

func (a api) register(w http.ResponseWriter, r *http.Request, _ url.Values) {
	a.credentials(w, r, true)
}

func (a api) me(w http.ResponseWriter, _ *http.Request, _ url.Values) {
	writeJSON(w, http.StatusOK, a.profile)
}

func (a api) saveBio(w http.ResponseWriter, r *http.Request, _ url.Values) {
	if !a.limit(w, r, accounts.Limit{Key: "bio:" + a.profile.ID, Window: time.Minute, Max: 12}) {
		return
	}
	var input struct {
		Bio *string `json:"bio"`
	}
	if !readJSON(w, r, 8192, &input) {
		return
	}
	if input.Bio == nil || utf8.RuneCountInString(*input.Bio) > 500 {
		invalidQuery(w, "Enter a bio of up to 500 characters.")
		return
	}
	profile, err := a.accounts.Store.PutBio(r.Context(), a.profile.ID, strings.TrimSpace(*input.Bio))
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (a api) logout(w http.ResponseWriter, r *http.Request, _ url.Values) {
	if !readJSON(w, r, 1024, &struct{}{}) {
		return
	}
	if err := a.accounts.Store.Logout(r.Context(), a.token(r)); err != nil {
		unavailable(w)
		return
	}
	a.sessionCookie(w, "", a.now())
	w.WriteHeader(http.StatusNoContent)
}

func (a api) avatar(w http.ResponseWriter, r *http.Request, _ url.Values) {
	data, mime, err := a.accounts.Store.Avatar(r.Context(), a.profile.ID)
	if err != nil {
		unavailable(w)
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "No profile picture has been uploaded.")
		return
	}
	w.Header().Set("Content-Type", mime)
	_, _ = w.Write(data)
}

func (a api) saveAvatar(w http.ResponseWriter, r *http.Request, _ url.Values) {
	if !trySlot(w, a.protection.uploads) {
		return
	}
	defer func() { <-a.protection.uploads }()
	if !a.limit(w, r, accounts.Limit{Key: "avatar:" + a.profile.ID, Window: time.Minute, Max: 8}) {
		return
	}
	var input struct {
		Image *[]byte `json:"image_base64"`
	}
	if !readJSON(w, r, 3<<20, &input) {
		return
	}
	if input.Image == nil {
		invalidQuery(w, "Send a JPEG or PNG, or an empty string to remove your profile picture.")
		return
	}
	var data []byte
	var mime string
	if len(*input.Image) != 0 {
		data, mime = cleanAvatar(*input.Image)
		if mime == "" {
			invalidQuery(w, "Choose a valid JPEG or PNG up to 2 MiB and 4 megapixels.")
			return
		}
	}
	profile, err := a.accounts.Store.PutAvatar(r.Context(), a.profile.ID, mime, data)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func cleanAvatar(data []byte) ([]byte, string) {
	if len(data) > 2<<20 {
		return nil, ""
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (kind != "jpeg" && kind != "png") || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 4_000_000 {
		return nil, ""
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || src.Bounds().Dx() != cfg.Width || src.Bounds().Dy() != cfg.Height {
		return nil, ""
	}
	longest := max(cfg.Width, cfg.Height, 512)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*512/longest), max(1, cfg.Height*512/longest)))
	for y := range dst.Bounds().Dy() {
		for x := range dst.Bounds().Dx() {
			dst.Set(x, y, src.At(src.Bounds().Min.X+x*cfg.Width/dst.Bounds().Dx(), src.Bounds().Min.Y+y*cfg.Height/dst.Bounds().Dy()))
		}
	}
	var buffer bytes.Buffer
	if kind == "jpeg" {
		err = jpeg.Encode(&buffer, dst, &jpeg.Options{Quality: 88})
	} else {
		err = png.Encode(&buffer, dst)
	}
	if err != nil {
		return nil, ""
	}
	return buffer.Bytes(), "image/" + kind
}
