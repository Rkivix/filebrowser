package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// One slot per account bucket bounds memory. Collisions only cause a fresh check.
type passwordProof struct {
	digest  []byte
	expires time.Time
}

var davProofs struct {
	sync.Mutex
	slots [256]passwordProof
}
var davProofKey = rand.Text()

func passwordDigest(user *users.User, password string) []byte {
	mac := hmac.New(sha256.New, []byte(davProofKey))
	mac.Write([]byte(strconv.FormatUint(user.ID, 10)))
	mac.Write([]byte{0})
	mac.Write([]byte(user.Username))
	mac.Write([]byte{0})
	mac.Write([]byte(user.Password))
	mac.Write([]byte{0})
	mac.Write([]byte(password))
	return mac.Sum(nil)
}

func webDAVPassword(w http.ResponseWriter, r *http.Request, d *Context, username, password string, fn handleFunc) (int, error) {
	cfg := settings.Config.Auth.Methods.PasswordAuth
	secure := r.TLS != nil || (settings.IsTrustedProxyPeer(r) && requestScheme(r) == "https")
	if !secure || !cfg.Enabled || cfg.EnforcedOtp || cfg.Recaptcha.Secret != "" || username == "" || settings.Config.Auth.Methods.NoAuth {
		return http.StatusUnauthorized, nil
	}
	user, err := state.GetUserByUsername(username)
	eligible := err == nil && user.LoginMethod == users.LoginMethodPassword && !user.RequirePasswordChange && user.TOTPSecret == "" && !user.HasPasskeyMFA()
	if authRateLimitActive() && isAuthLockout(GetRemoteIP(r), strings.ToLower(username)) {
		w.Header().Set("Retry-After", strconv.Itoa(authLockoutRetryAfterSecs()))
		return http.StatusTooManyRequests, nil
	}
	digest := passwordDigest(&user, password)
	slot := &davProofs.slots[byte(user.ID)]
	davProofs.Lock()
	hit := eligible && time.Now().Before(slot.expires) && hmac.Equal(slot.digest, digest)
	davProofs.Unlock()
	if !hit {
		// Charge credential checks independently of the eventual file operation.
		check := withAuthRateLimitCredential(true, func(_ http.ResponseWriter, _ *http.Request, _ *Context) (int, error) {
			hash := utils.InvalidPasswordHash
			if eligible {
				hash = user.Password
			}
			if utils.CheckPwd(password, hash) != nil || !eligible {
				return http.StatusUnauthorized, nil
			}
			return http.StatusOK, nil
		})
		login := r.Clone(r.Context())
		query := login.URL.Query()
		query.Set("username", strings.ToLower(username))
		login.URL.RawQuery = query.Encode()
		if status, err := check(w, login, d); status != http.StatusOK {
			return status, err
		}
		if err := r.Context().Err(); err != nil {
			return http.StatusRequestTimeout, err
		}
		davProofs.Lock()
		*slot = passwordProof{digest, time.Now().Add(5 * time.Minute)}
		davProofs.Unlock()
	}
	d.User = &user
	SetUserInResponseWriter(w, d.User)
	return fn(w, r, d)
}
