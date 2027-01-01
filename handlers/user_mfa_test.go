package handlers

import (
	"crypto/sha1"
	"io"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/otp"
	"zgo.at/zstd/ztest"
)

// Knowing just the password should not be enough to get a session.
func TestUserMFASession(t *testing.T) {
	ctx := gctest.DB(t)

	user := User(ctx)
	if err := user.EnableTOTP(ctx); err != nil {
		t.Fatal(err)
	}

	post := func(path string, form map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r, rr := newTest(ctx, "POST", path, nil)
		body, ct, err := ztest.MultipartForm(form)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", ct)
		r.Body = io.NopCloser(body)
		r.Host = Site(ctx).Code + "." + goatcounter.Config(ctx).Domain
		newBackend(ctx).ServeHTTP(rr, r)
		return rr
	}

	rr := post("/user/requestlogin", map[string]string{
		"email": "test@gctest.localhost", "password": "coconuts"})
	ztest.Code(t, rr, 200)

	form := make(map[string]string)
	for _, m := range regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]+)">`).
		FindAllStringSubmatch(rr.Body.String(), -1) {
		form[m[1]] = m[2]

		var u goatcounter.User
		if err := u.ByTokenAndSite(ctx, m[2]); err == nil {
			t.Errorf("%q in the MFA form is a valid session token", m[1])
		}
	}

	session := func(rr *httptest.ResponseRecorder) bool {
		return strings.HasPrefix(rr.Header().Get("Set-Cookie"), "key=")
	}

	form["totp_token"] = "nope"
	if rr := post("/user/totplogin", form); session(rr) {
		t.Error("got a session with a wrong token")
	}

	form["totp_token"] = otp.New(user.TOTPSecret, 6, sha1.New, otp.TOTP(30*time.Second, time.Now)).Token(0)
	if rr := post("/user/totplogin", form); !session(rr) {
		t.Errorf("no session with the correct token: %d %s", rr.Code, rr.Header())
	}
	if rr := post("/user/totplogin", form); session(rr) {
		t.Error("login can be used twice")
	}
}
