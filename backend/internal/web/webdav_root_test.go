package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestWebDAVVirtualRoot(t *testing.T) {
	a, b := setupWebDAVTestEnv(t)
	u := &users.User{ID: 1, FrontendUser: users.FrontendUser{Username: "reader"}, BackendScopes: []users.BackendScope{{Path: a, Scope: "/"}, {Path: b, Scope: "/"}}, Version: users.SourcePermissionsMigrationVersion}
	perms := webDAVPermsForPaths(true, false, false, false, a)
	perms[b] = users.DenyAllSourceFilePermissions()
	applyBackendSourcePerms(u, perms)
	d := &Context{User: u}
	initTestIndex(t, "source1", a)
	for _, suffix := range []string{"", "/"} {
		req := httptest.NewRequest("PROPFIND", "/dav/source1"+suffix, nil)
		req.SetPathValue("source", "source1")
		req.Header.Set("Depth", "1")
		rec := httptest.NewRecorder()
		if _, err := webDAVHandler(rec, req, d); err != nil || rec.Code != 207 || !strings.Contains(rec.Body.String(), "/dav/source1/public/") {
			t.Errorf("source %q: %v %d %s", suffix, err, rec.Code, rec.Body.String())
		}
	}
	for _, tc := range []struct {
		method, depth string
		status        int
		show          bool
	}{
		{"PROPFIND", "1", 207, true}, {"PROPFIND", "0", 207, false}, {"PROPFIND", "infinity", 403, false}, {"OPTIONS", "", 200, false}, {"DELETE", "", 405, false},
	} {
		r := httptest.NewRequest(tc.method, "/dav/", nil)
		r.Header.Set("Depth", tc.depth)
		w := httptest.NewRecorder()
		wrapHandler(func(w http.ResponseWriter, r *http.Request, _ *Context) (int, error) { return webDAVRoot(w, r, d) })(w, r)
		body := w.Body.String()
		if w.Code != tc.status || strings.Contains(body, "source2") || strings.Contains(body, "/dav/source1/") != tc.show {
			t.Errorf("%+v: %d %s", tc, w.Code, body)
		}
	}
	w := httptest.NewRecorder()
	_, err := sourceFoldersHandler(w, httptest.NewRequest("GET", "/api/source-folders", nil), d)
	if err != nil || strings.TrimSpace(w.Body.String()) != `["source1"]` {
		t.Fatalf("folders: %v %s", err, w.Body.String())
	}
}

func TestWebDAVPasswordLogin(t *testing.T) {
	setupWebDAVTestEnv(t)
	cfg := &settings.Config
	oldHTTP, oldAuth := cfg.Http, cfg.Auth
	t.Cleanup(func() { cfg.Http = oldHTTP; cfg.Auth = oldAuth })
	cfg.Auth.Methods.PasswordAuth.Enabled = true
	cfg.Auth.Methods.NoAuth = false
	cfg.Http.TrustProxyHeaders = true
	cfg.Http.TrustedProxies = []string{"127.0.0.1"}
	cfg.Http.DisableRateLimit = true
	u := &users.User{FrontendUser: users.FrontendUser{Username: "davtest", LoginMethod: users.LoginMethodPassword}}
	const pw = "local+pass%word.1.2"
	if err := state.CreateUser(u, pw); err != nil {
		t.Fatal(err)
	}
	handler := withBasicAuth(func(_ http.ResponseWriter, _ *http.Request, d *Context) (int, error) {
		if d.User.Username != "davtest" || d.Token != "" {
			t.Fatal("unexpected identity or token")
		}
		return 204, nil
	})
	check := func(peer, password string, want int) {
		t.Helper()
		r := httptest.NewRequest("OPTIONS", "/dav/", nil)
		r.RemoteAddr = peer + ":1234"
		r.Header.Set("X-Forwarded-Proto", "https")
		r.SetBasicAuth("davtest", password)
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body.String())
		}
	}
	const local = "127.0.0.1"
	cfg.Http.WebDAVPasswordAuth = false
	check(local, pw, 401)
	cfg.Http.WebDAVPasswordAuth = true
	check("192.0.2.1", pw, 401)
	start := time.Now()
	check(local, pw, 204)
	t.Log("first", time.Since(start))
	start = time.Now()
	check(local, pw, 204)
	t.Log("cached", time.Since(start))
	check(local, "wrong", 401)
	cfg.Auth.Methods.PasswordAuth.EnforcedOtp = true
	check(local, pw, 401)
	cfg.Auth.Methods.PasswordAuth.EnforcedOtp = false
	if err := state.UpdateUser(u, "new-local-secret", "password"); err != nil {
		t.Fatal(err)
	}
	check(local, pw, 401)
	check(local, "new-local-secret", 204)
}

func TestSourceFoldersWithDeniedRoot(t *testing.T) {
	root, _ := setupWebDAVTestEnv(t)
	initTestIndex(t, "source1", root)
	u := &users.User{ID: 1, FrontendUser: users.FrontendUser{Username: "reader"}, BackendScopes: []users.BackendScope{{Path: root, Scope: "/"}}, Version: users.SourcePermissionsMigrationVersion}
	applyBackendSourcePerms(u, webDAVPermsForPaths(true, false, false, false, root))
	d := &Context{User: u}
	check := func(step string, web, dav bool) {
		t.Helper()
		if got := len(sourceFolders(d, true)) == 1; got != web {
			t.Errorf("%s: web lists source: %v", step, got)
		}
		if got := len(sourceFolders(d, false)) == 1; got != dav {
			t.Errorf("%s: WebDAV lists source: %v", step, got)
		}
	}
	check("no rules", true, true)
	if err := state.DenyUser(root, utils.IndexPathFromNormalized("/", true), u.Username); err != nil {
		t.Fatal(err)
	}
	check("root denied", false, false)
	if err := state.AllowUser(root, utils.IndexPathFromNormalized("/public", true), u.Username); err != nil {
		t.Fatal(err)
	}
	check("one folder allowed", true, false)
}
