package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brushknight/agents-deck/backend/internal/devices"
	"github.com/brushknight/agents-deck/backend/internal/model"
	"github.com/brushknight/agents-deck/backend/internal/pets"
	"github.com/brushknight/agents-deck/backend/internal/service"
	"github.com/brushknight/agents-deck/backend/internal/store"
)

func TestMain(m *testing.M) {
	// Nothing here may read or write the real data folder (accounts read config.json there).
	dir, _ := os.MkdirTemp("", "admin-test-home")
	os.Setenv("AGENTSTERM_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// ---- fakes ---------------------------------------------------------------------------------

// fakeLogin stands in for launchd: it only counts.
type fakeLogin struct {
	mu                   sync.Mutex
	registered           bool
	installs, uninstalls int
}

func (l *fakeLogin) Install(io.Writer) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.installs++
	l.registered = true
	return nil
}
func (l *fakeLogin) Uninstall(io.Writer) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.uninstalls++
	l.registered = false
	return nil
}
func (l *fakeLogin) Registration() service.Registration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return service.Registration{Kind: "launchd", Registered: l.registered}
}

type rig struct {
	a   *Admin
	h   http.Handler
	dir string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	st := store.New("", "test-host", "0.1.0")
	reg := &devices.Registry{Path: filepath.Join(dir, "devices.json")}
	r := &rig{dir: dir}
	r.a = &Admin{
		Version: "0.1.0", Platform: "darwin/arm64", Install: "brew", Started: time.Now().Add(-time.Hour),
		Store: st, Devices: reg, Config: filepath.Join(dir, "config.json"), DataDir: dir, LogFile: filepath.Join(dir, "agentd.log"),
	}
	r.h = r.a.Handler()
	t.Cleanup(r.a.Wait)
	return r
}

func (r *rig) do(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// ---- system and settings --------------------------------------------------------------------

func TestSystemShape(t *testing.T) {
	r := newRig(t)
	r.a.Devices.AddBrowser("phone", devices.Act, "h1")
	r.a.Devices.Seen("phone")
	code, out := r.do(t, "GET", "/admin/v1/system", "")
	if code != 200 {
		t.Fatalf("system: %d", code)
	}
	for _, k := range []string{"version", "platform", "install", "started", "devices"} {
		if _, ok := out[k]; !ok {
			t.Errorf("no %q in %v", k, out)
		}
	}
	if d := out["devices"].(map[string]any); d["total"] != 1.0 || d["online"] != 1.0 {
		t.Errorf("devices: %v", d)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	r := newRig(t)
	login := &fakeLogin{}
	r.a.Login = login
	r.a.NetworkOn = true
	os.WriteFile(r.a.Config, []byte(`{"term":"tmux"}`), 0o600)

	code, out := r.do(t, "PATCH", "/admin/v1/settings",
		`{"notifications":"finished","sound":true,"restore":"auto","sessions":"auto","pets":true,"network":false}`)
	if code != 200 {
		t.Fatalf("patch: %d %v", code, out)
	}
	if out["restartNeeded"] != true {
		t.Errorf("turning the network off needs a restart: %v", out)
	}
	_, got := r.do(t, "GET", "/admin/v1/settings", "")
	for k, v := range map[string]any{"notifications": "finished", "sound": true, "restore": "auto", "sessions": "auto", "pets": true, "network": false} {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	cfg, _ := os.ReadFile(r.a.Config)
	if !strings.Contains(string(cfg), `"term": "tmux"`) {
		t.Errorf("config.json lost a key:\n%s", cfg)
	}
	for _, bad := range []string{`{"notifications":"loud"}`, `{"restore":"never"}`, `{"sessions":"all"}`, `nope`,
		`{"petFirstLevel":10}`, `{"petStep":1}`, `{"petStep":4.5}`} {
		if code, _ := r.do(t, "PATCH", "/admin/v1/settings", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	// Agent pets: on by default, with its levels, kept as one object.
	if got["petFirstLevel"] != 50000.0 || got["petStep"] != 1.25 {
		t.Errorf("pet levels: %v %v", got["petFirstLevel"], got["petStep"])
	}
	if code, out := r.do(t, "PATCH", "/admin/v1/settings", `{"pets":false,"petFirstLevel":20000,"petStep":1.5}`); code != 200 {
		t.Fatalf("pet levels: %d %v", code, out)
	}
	_, got = r.do(t, "GET", "/admin/v1/settings", "")
	// Agent pets can't be turned off for now: "off" is kept in config.json,
	// but the effective value is on (pets.AlwaysOn).
	if got["pets"] != pets.AlwaysOn || got["petFirstLevel"] != 20000.0 || got["petStep"] != 1.5 {
		t.Errorf("pets after the patch: %v %v %v", got["pets"], got["petFirstLevel"], got["petStep"])
	}
	if cfg, _ := os.ReadFile(r.a.Config); !strings.Contains(string(cfg), `"firstLevel": 20000`) || !strings.Contains(string(cfg), `"on": false`) {
		t.Errorf("config.json pets:\n%s", cfg)
	}
	os.WriteFile(r.a.Config, []byte(`{"term":"tmux"}`), 0o600)
	if _, got = r.do(t, "GET", "/admin/v1/settings", ""); got["pets"] != true {
		t.Error("no pets key: on by default")
	}
	// Start at login: registered after the answer went out.
	if code, _ := r.do(t, "PATCH", "/admin/v1/settings", `{"startAtLogin":true}`); code != 200 {
		t.Fatalf("start at login: %d", code)
	}
	for deadline := time.Now().Add(3 * time.Second); login.Registration().Registered == false && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if !login.Registration().Registered {
		t.Error("start at login didn't register the service")
	}
}

// ---- devices ---------------------------------------------------------------------------------

func TestDevices(t *testing.T) {
	r := newRig(t)
	r.a.Devices.AddBrowser("phone", devices.Act, "h1")
	r.a.Devices.AddNetwork("tablet", devices.View, "01", "ff")
	_, out := r.do(t, "GET", "/admin/v1/devices", "")
	if rows := out["devices"].([]any); len(rows) != 2 {
		t.Fatalf("devices: %v", out)
	}
	if code, _ := r.do(t, "POST", "/admin/v1/devices/phone/rename", `{"name":"Desk phone"}`); code != 204 {
		t.Errorf("rename: %d", code)
	}
	if code, _ := r.do(t, "POST", "/admin/v1/devices/phone/scope", `{"scope":"view"}`); code != 204 {
		t.Errorf("scope: %d", code)
	}
	if code, _ := r.do(t, "POST", "/admin/v1/devices/phone/revoke", ""); code != 204 {
		t.Errorf("revoke: %d", code)
	}
	_, out = r.do(t, "GET", "/admin/v1/devices", "")
	found := false
	for _, row := range out["devices"].([]any) {
		m := row.(map[string]any)
		if m["id"] == "phone" {
			found = true
			if m["name"] != "Desk phone" || m["scope"] != "view" || m["state"] != "revoked" || m["kind"] != "browser" {
				t.Errorf("phone: %v", m)
			}
		}
	}
	if !found {
		t.Error("phone missing")
	}
	if code, _ := r.do(t, "POST", "/admin/v1/devices/phone/update", ""); code != 404 {
		t.Errorf("update is gone: %d", code)
	}
	if code, _ := r.do(t, "POST", "/admin/v1/devices/phone/remove", ""); code != 204 {
		t.Errorf("remove: %d", code)
	}
	if code, _ := r.do(t, "POST", "/admin/v1/devices/phone/revoke", ""); code != 404 {
		t.Errorf("removed device: %d", code)
	}
}

// ---- diagnostics ---------------------------------------------------------------------------

func TestDiagnosticsLeaveOutNames(t *testing.T) {
	r := newRig(t)
	home, _ := os.UserHomeDir()
	r.a.Store.Add(&store.Entry{A: model.Agent{ID: "a1", Title: "payments-refactor", Tool: "claude", Status: model.Idle,
		Cwd: "/Users/alice/dev/acme-secret", Folder: "acme-secret", Branch: "fix-billing", LastPrompt: "rotate the stripe keys"}})
	r.a.Devices.AddBrowser("kitchen-phone", devices.Act, "h1")
	r.a.setLabel("kitchen-phone", "Kitchen panel")
	r.a.Devices.AddNetwork("alices-phone", devices.View, "01", "ff")
	log := strings.Join([]string{
		`2026/11/10 10:42:07 board "Kitchen panel" connected over Wi-Fi from 192.0.2.40`,
		`2026/11/10 10:42:08 agent payments-refactor is waiting for an answer`,
		`2026/11/10 10:42:09 resumed in /Users/alice/dev/acme-secret on fix-billing`,
		`2026/11/10 10:42:10 hooks written to ` + home + `/.claude/settings.json`,
		`2026/11/10 10:42:11 paired alices-phone (view) from fe80::1c2d:3e4f:5a6b:7c8d`,
		`2026/11/10 10:42:13 prompt: rotate the stripe keys`,
		`2026/11/10 10:42:14 mac 02:00:00:00:00:99, mail someone@example.com`,
		`2026/11/10 10:42:15 web: GET /admin/v1/system 200`,
		`2026/11/10 10:42:16 C:\Users\alice\projects\acme-secret\notes.txt`,
	}, "\n")
	os.WriteFile(r.a.LogFile, []byte(log+"\n"), 0o600)
	_, out := r.do(t, "GET", "/admin/v1/diagnostics", "")
	report := out["report"].(string)
	logs, _ := json.Marshal(out["log"])
	for _, secret := range []string{"payments-refactor", "acme-secret", "alice", "Kitchen panel", "fix-billing", "stripe", "192.0.2.40",
		"fe80", home, "02:00:00:00:00:99", "someone@example.com", "kitchen-phone", "test-host"} {
		if secret == "" {
			continue
		}
		if strings.Contains(strings.ToLower(report), strings.ToLower(secret)) || strings.Contains(strings.ToLower(string(logs)), strings.ToLower(secret)) {
			t.Errorf("the report holds %q:\n%s", secret, report)
		}
	}
	for _, want := range []string{"version:   0.1.0", "darwin/arm64", "1 × browser", "/admin/v1/system", "2026/11/10 10:42:15"} {
		if !strings.Contains(report, want) {
			t.Errorf("the report lost %q:\n%s", want, report)
		}
	}
}

func TestUnknownCall(t *testing.T) {
	r := newRig(t)
	if code, out := r.do(t, "GET", "/admin/v1/nope", ""); code != 404 || out["error"] == nil {
		t.Errorf("%d %v", code, out)
	}
}

func TestSettingsUsageEverySession(t *testing.T) {
	r := newRig(t)
	_, got := r.do(t, "GET", "/admin/v1/settings", "")
	if got["usageEverySession"] != false {
		t.Errorf("default: %v", got["usageEverySession"])
	}
	if code, _ := r.do(t, "PATCH", "/admin/v1/settings", `{"usageEverySession":true}`); code != 501 {
		t.Errorf("without the hook: %d, want 501", code)
	}
	var calls []bool
	r.a.UsageEverySession = func(on bool) error { calls = append(calls, on); return nil }
	if code, out := r.do(t, "PATCH", "/admin/v1/settings", `{"usageEverySession":true}`); code != 200 {
		t.Fatalf("on: %d %v", code, out)
	}
	if _, got = r.do(t, "GET", "/admin/v1/settings", ""); got["usageEverySession"] != true {
		t.Errorf("after on: %v", got["usageEverySession"])
	}
	r.a.UsageEverySession = func(on bool) error {
		calls = append(calls, on)
		return errors.New("settings.json: not a JSON object; left alone")
	}
	code, out := r.do(t, "PATCH", "/admin/v1/settings", `{"usageEverySession":false}`)
	if code != 200 || !strings.Contains(fmt.Sprint(out["message"]), "left alone") {
		t.Errorf("off with an error: %d %v", code, out)
	}
	if len(calls) != 2 || !calls[0] || calls[1] {
		t.Errorf("calls %v", calls)
	}
}
