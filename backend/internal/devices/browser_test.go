package devices

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserDevice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	r := &Registry{Path: path}
	if err := r.AddBrowser("phone", Act, "h1"); err != nil {
		t.Fatal(err)
	}
	if d, ok := r.ByToken("h1"); !ok || d.Name != "phone" || d.Kind != Browser || d.Scope != Act {
		t.Fatalf("by token: %+v %v", d, ok)
	}
	if _, ok := r.ByToken("h2"); ok {
		t.Error("wrong hash accepted")
	}
	if _, ok := r.ByToken(""); ok {
		t.Error("empty hash accepted")
	}
	// Persisted.
	if _, ok := (&Registry{Path: path}).ByToken("h1"); !ok {
		t.Fatal("not saved")
	}
	// Pairing again replaces the token (and un-revokes: a fresh pairing).
	_ = r.Revoke("phone")
	if _, ok := r.ByToken("h1"); ok {
		t.Error("revoked browser still active")
	}
	if err := r.AddBrowser("phone", View, "h2"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.ByToken("h1"); ok {
		t.Error("old token still works")
	}
	if d, ok := r.ByToken("h2"); !ok || d.Scope != View {
		t.Errorf("new token: %+v %v", d, ok)
	}
	// A name of another kind is refused, both ways.
	_ = r.AddNetwork("panel", Act, "ab", "sha256:00")
	if err := r.AddBrowser("panel", Act, "h3"); err == nil {
		t.Error("browser took a network device's name")
	}
	if err := r.AddNetwork("phone", Act, "cd", "sha256:01"); err == nil {
		t.Error("network device took a browser's name")
	}
	// A certificate serial never finds a browser.
	if _, ok := r.ByCertSerial(""); ok {
		t.Error("empty serial matched")
	}
}

func TestShortPairingCode(t *testing.T) {
	eq := func(a, b string) bool { return a == b }
	r := &Registry{Path: filepath.Join(t.TempDir(), "devices.json")}
	c := NewShortCode()
	if len(c) != 8 || strings.ContainsAny(c, "01ILO") || NormalizeCode(c) != c {
		t.Fatalf("code %q", c)
	}
	// Typed any way: lower case, a dash, spaces.
	_ = r.NewPairingCode("phone", Act, c)
	if n, _, ok := r.RedeemPairingCode(" "+strings.ToLower(c[:4])+"-"+c[4:]+" ", eq); !ok || n != "phone" {
		t.Fatal("typed code refused")
	}
	// Ten wrong guesses throw away the codes waiting, so guessing can't win.
	_ = r.NewPairingCode("phone", Act, c)
	for range 10 {
		r.RedeemPairingCode("WRONGXYZ", eq)
	}
	if _, _, ok := r.RedeemPairingCode(c, eq); ok {
		t.Error("code still works after 10 wrong guesses")
	}
	// Fewer than ten don't.
	_ = r.NewPairingCode("phone", Act, c)
	for range 9 {
		r.RedeemPairingCode("WRONGXYZ", eq)
	}
	if _, _, ok := r.RedeemPairingCode(c, eq); !ok {
		t.Error("code lost after 9 wrong guesses")
	}
}
