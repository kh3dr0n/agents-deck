package server

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"testing/fstest"
)

// browserClient: no client certificate, a cookie jar, like a phone's browser.
func browserClient(s *Server) *http.Client {
	c := clientFor(s, "")
	c.Jar, _ = cookiejar.New(nil)
	return c
}

func send(t *testing.T, c *http.Client, method, url, body string, hdr map[string]string) *http.Response {
	t.Helper()
	r, _ := http.NewRequest(method, url, strings.NewReader(body))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	res, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res
}

func TestBrowserPairing(t *testing.T) {
	s, ctl := newTestServer()
	s.Static = fstest.MapFS{"phone.html": {Data: []byte("phone")}, "settings.html": {Data: []byte("settings")},
		"deck-core.js": {Data: []byte("x")}}
	srv, _ := tlsServer(t, s, "")
	origin := map[string]string{"Origin": srv.URL, "Content-Type": "application/json"}
	phone := browserClient(s)

	// The page itself is served to anyone; nothing else static is.
	if r := send(t, phone, "GET", srv.URL+"/", "", nil); r.StatusCode != 200 {
		t.Fatalf("GET /: %d", r.StatusCode)
	}
	if r := send(t, phone, "GET", srv.URL+"/deck-core.js", "", nil); r.StatusCode != 200 {
		t.Fatalf("GET deck-core.js: %d", r.StatusCode)
	}
	if r := send(t, phone, "GET", srv.URL+"/settings.html", "", nil); r.StatusCode == 200 {
		t.Fatal("settings.html served on the network")
	}
	// Not paired yet.
	if r := send(t, phone, "GET", srv.URL+"/v1/state", "", nil); r.StatusCode != 401 {
		t.Fatalf("unpaired state: %d", r.StatusCode)
	}
	// A wrong code, and a right code from another site, fail.
	if r := send(t, phone, "POST", srv.URL+"/v1/pair/browser", `{"code":"nope"}`, origin); r.StatusCode != 401 {
		t.Fatalf("wrong code: %d", r.StatusCode)
	}
	_ = s.Devices.NewPairingCode("phone", "act", "code1")
	if r := send(t, phone, "POST", srv.URL+"/v1/pair/browser", `{"code":"code1"}`,
		map[string]string{"Origin": "https://evil.example"}); r.StatusCode != 403 {
		t.Fatalf("cross-site pairing: %d", r.StatusCode)
	}
	r := send(t, phone, "POST", srv.URL+"/v1/pair/browser", `{"code":"code1"}`, origin)
	if r.StatusCode != 200 {
		t.Fatalf("pair: %d", r.StatusCode)
	}
	var ck *http.Cookie
	for _, c := range r.Cookies() {
		if c.Name == browserCookie {
			ck = c
		}
	}
	if ck == nil || !ck.Secure || !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie: %+v", ck)
	}
	if r := send(t, phone, "POST", srv.URL+"/v1/pair/browser", `{"code":"code1"}`, origin); r.StatusCode != 401 {
		t.Fatalf("code reused: %d", r.StatusCode)
	}
	if d, ok := s.Devices.Get("phone"); !ok || d.Kind != "browser" || strings.Contains(d.TokenHash, strings.SplitN(ck.Value, ":", 2)[1]) {
		t.Fatalf("device: %+v", d)
	}

	// Paired: the API works, under the device's scope and the same-origin rule.
	if r := send(t, phone, "GET", srv.URL+"/v1/state", "", nil); r.StatusCode != 200 {
		t.Fatalf("paired state: %d", r.StatusCode)
	}
	if r := send(t, phone, "POST", srv.URL+"/v1/agents/a1/focus", "", nil); r.StatusCode != 403 {
		t.Fatalf("write without Origin: %d", r.StatusCode)
	}
	if r := send(t, phone, "POST", srv.URL+"/v1/agents/a1/focus", "", map[string]string{"Origin": "https://evil.example"}); r.StatusCode != 403 {
		t.Fatalf("cross-site write: %d", r.StatusCode)
	}
	if r := send(t, phone, "POST", srv.URL+"/v1/agents/a1/focus", "", origin); r.StatusCode != 204 {
		t.Fatalf("focus: %d", r.StatusCode)
	}
	if r := send(t, phone, "POST", srv.URL+"/v1/agents/a1/dismiss", "", origin); r.StatusCode != 403 {
		t.Fatalf("act scope dismissed: %d", r.StatusCode)
	}
	_ = ctl
	// Never the board or machine endpoints, never the management API.
	for _, p := range []string{"/v1/link", "/v1/firmware/t4s3/0.5.0", "/node/v1/hello", "/admin/v1/system"} {
		if r := send(t, phone, "GET", srv.URL+p, "", nil); r.StatusCode < 400 {
			t.Errorf("%s: %d", p, r.StatusCode)
		}
	}
	// A forged cookie (right name, wrong token) fails.
	forged := browserClient(s)
	forged.Jar.SetCookies(r.Request.URL, []*http.Cookie{{Name: browserCookie, Value: "phone:" + strings.Repeat("0", 64)}})
	if r := send(t, forged, "GET", srv.URL+"/v1/state", "", nil); r.StatusCode != 401 {
		t.Fatalf("forged cookie: %d", r.StatusCode)
	}
	// Revoking cuts it off at once.
	_ = s.Devices.Revoke("phone")
	if r := send(t, phone, "GET", srv.URL+"/v1/state", "", nil); r.StatusCode != 401 {
		t.Fatalf("revoked: %d", r.StatusCode)
	}
	// A code for a name another kind of device holds doesn't take it over.
	_ = s.Devices.NewPairingCode("panel", "admin", "code2")
	if r := send(t, browserClient(s), "POST", srv.URL+"/v1/pair/browser", `{"code":"code2"}`, origin); r.StatusCode != 409 {
		t.Fatalf("took a certificate device's name: %d", r.StatusCode)
	}
}
