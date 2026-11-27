package server

// Browsers on the network (a phone): the phone page on the network listener,
// paired with the one-time code from `agentctl pair <name>`. This fork's
// addition: a browser can't present a device certificate it made itself, so
// it keeps a random token in a cookie instead. Only the token's SHA-256 is
// kept (devices.Device.TokenHash); the device has a name, a scope, the audit
// log and `agentctl devices revoke`, like any other.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/brushknight/agents-deck/backend/internal/devices"
)

const browserCookie = "adeck_browser"

// phoneFiles are the static files the network listener serves to anyone:
// the phone page and what it imports. They hold no data.
var phoneFiles = map[string]bool{
	"/phone.html": true, "/phone.js": true, "/phone.css": true, "/settings.css": true,
	"/deck-core.js": true, "/pets.js": true, "/pet-poses.js": true,
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// servePhoneStatic serves the phone page's files; false when r isn't one.
func (s *Server) servePhoneStatic(w http.ResponseWriter, r *http.Request) bool {
	if s.Static == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	p := r.URL.Path
	switch {
	case p == "/":
		http.ServeFileFS(w, r, s.Static, "phone.html")
		return true
	case phoneFiles[p], strings.HasPrefix(p, "/fonts/") && !strings.Contains(p, ".."):
		http.ServeFileFS(w, r, s.Static, strings.TrimPrefix(p, "/"))
		return true
	}
	return false
}

// browserOf is the active browser device whose cookie came with r.
func (s *Server) browserOf(r *http.Request) (devices.Device, bool) {
	if s.Devices == nil {
		return devices.Device{}, false
	}
	c, err := r.Cookie(browserCookie)
	if err != nil {
		return devices.Device{}, false
	}
	name, token, ok := strings.Cut(c.Value, ":")
	if !ok || len(token) != 64 {
		return devices.Device{}, false
	}
	d, ok := s.Devices.ByToken(hashToken(token))
	if !ok || d.Name != name {
		return devices.Device{}, false
	}
	return d, true
}

// sameOrigin: a write from the page itself (not another site's page).
func sameOrigin(r *http.Request) bool {
	return r.Header.Get("Origin") == "https://"+r.Host
}

// pairBrowser: POST /v1/pair/browser {"code"} → {"name", "scope"} and the
// cookie. The code is the one `agentctl pair <name>` prints (2 minutes,
// single use).
func (s *Server) pairBrowser(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "bad origin")
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json")
		return
	}
	name, scope, ok := s.Devices.RedeemPairingCode(strings.TrimSpace(body.Code), equal)
	if !ok {
		time.Sleep(300 * time.Millisecond) // slow down guessing
		writeErr(w, http.StatusUnauthorized, "pairing code expired or wrong: run `agentctl pair` again")
		return
	}
	token := RandomToken()
	if err := s.Devices.AddBrowser(name, scope, hashToken(token)); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{Name: browserCookie, Value: name + ":" + token, Path: "/",
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 365 * 24 * 3600})
	if s.Audit != nil {
		s.Audit.Log(devices.AuditEntry{Device: name, Action: "pair", Status: http.StatusOK, Detail: "browser, scope " + string(scope)})
	}
	log.Printf("paired browser %s (%s)", name, scope)
	writeJSON(w, http.StatusOK, map[string]string{"name": name, "scope": string(scope)})
}

// PhonePage is the phone page's address for a phone on this network: the
// first LAN address (phones often can't resolve .local names), else the
// listener's own URL.
func (s *Server) PhonePage() string {
	for _, h := range s.DeviceHosts {
		if !strings.HasSuffix(h, ".local") && h != "" {
			if strings.Contains(h, ":") {
				h = "[" + h + "]"
			}
			return "https://" + h + ":" + strconv.Itoa(s.DevicePort) + "/"
		}
	}
	return s.DeviceURL + "/"
}
