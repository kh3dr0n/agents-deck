package admin

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/brushknight/agents-deck/backend/internal/cpuguard"
	"github.com/brushknight/agents-deck/backend/internal/devices"
	"github.com/brushknight/agents-deck/backend/internal/pets"
	"github.com/brushknight/agents-deck/backend/internal/qrtext"
)

// System is GET /admin/v1/system: the service at a glance.
type System struct {
	Version  string    `json:"version"`
	Platform string    `json:"platform"`
	Install  string    `json:"install"`
	Started  time.Time `json:"started"`
	Devices  struct {
		Online int `json:"online"`
		Total  int `json:"total"`
	} `json:"devices"`
	// CPU is the CPU guard: how busy the computer is and what is held.
	// Absent while the guard is off.
	CPU *cpuguard.State `json:"cpu,omitempty"`
}

// SystemNow is the status line's numbers.
func (a *Admin) SystemNow() System {
	var s System
	s.Version, s.Platform, s.Install, s.Started = a.Version, a.Platform, a.Install, a.Started.UTC().Truncate(time.Second)
	devs := a.deviceRows()
	for _, d := range devs {
		if d.State == "revoked" {
			continue
		}
		s.Devices.Total++
		if d.Online {
			s.Devices.Online++
		}
	}
	if a.Guard != nil {
		if g, ok := a.Guard.State(); ok {
			s.CPU = &g
		}
	}
	return s
}

func (a *Admin) system(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.SystemNow())
}

// cpuRelease: POST /admin/v1/cpu/release is Send them now: the CPU guard
// stops holding queued prompts until the computer is calm again.
func (a *Admin) cpuRelease(w http.ResponseWriter, r *http.Request) {
	if a.Guard == nil {
		writeErr(w, http.StatusNotFound, "this service has no CPU guard")
		return
	}
	a.Guard.Release()
	g, _ := a.Guard.State()
	writeJSON(w, http.StatusOK, g)
}

// cpuSlow: POST /admin/v1/cpu/slow/{id} is Slow it (background mode for
// the agent while the computer is busy), .../full-speed/{id} is Full speed
// (out of it until the next busy spell). Both answer the guard, as release.
func (a *Admin) cpuSlow(slow bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.Slower == nil || a.Guard == nil {
			writeErr(w, http.StatusNotFound, "this service doesn't slow agents")
			return
		}
		do := a.Slower.FullSpeed
		if slow {
			do = a.Slower.SlowNow
		}
		writeSlow(w, a.Guard, do(r.PathValue("id")))
	}
}

func writeSlow(w http.ResponseWriter, guard *cpuguard.Guard, err error) {
	switch {
	case errors.Is(err, cpuguard.ErrCantSlow):
		writeErr(w, http.StatusNotImplemented, err.Error())
	case errors.Is(err, cpuguard.ErrNotBusy), errors.Is(err, cpuguard.ErrNoTerminal), errors.Is(err, cpuguard.ErrNotSlowed):
		writeErr(w, http.StatusConflict, err.Error())
	case err != nil:
		writeErr(w, http.StatusInternalServerError, err.Error())
	default:
		g, _ := guard.State()
		writeJSON(w, http.StatusOK, g)
	}
}

// DropCPUOverride takes an override that is over out of config.json
// (cpuguard.Guard.Ended), unless another one replaced it since.
func (a *Admin) DropCPUOverride(o cpuguard.Override) {
	err := a.editConfig(func(cfg map[string]any) error {
		g := cpuguard.FromConfig(cfg["cpuGuard"])
		if g.Override != nil && g.Override.Until.Equal(o.Until) && g.Override.Limit == o.Limit {
			g.Override = nil
			cfg["cpuGuard"] = g
		}
		return nil
	})
	if err != nil {
		log.Printf("cpu guard: can't drop the limit that is over from config.json: %v", err)
	}
}

// ---- settings -------------------------------------------------------------------

// Notification modes.
const (
	NotifyOff       = "off"       // never
	NotifyAttention = "attention" // when an agent needs you
	NotifyFinished  = "finished"  // also when one finishes

	RestoreAsk  = "ask"
	RestoreAuto = "auto"

	SessionsPick = "pick" // Claude sessions started elsewhere join when you add them
	SessionsAuto = "auto" // each one joins the deck by itself
)

// Settings is GET /admin/v1/settings: every setting as one document.
type Settings struct {
	// StartAtLogin is nil where this platform has no way to start the
	// service at login; LoginNote says what is off about it.
	StartAtLogin *bool  `json:"startAtLogin"`
	LoginKind    string `json:"loginKind,omitempty"`
	LoginNote    string `json:"loginNote,omitempty"`

	Notifications string `json:"notifications"` // off | attention | finished
	Sound         bool   `json:"sound"`
	Restore       string `json:"restore"`  // ask | auto
	Sessions      string `json:"sessions"` // pick | auto: Claude sessions started outside the deck
	// UsageEverySession: every Claude session reports its usage limits,
	// through the deck's status line in each account's settings.json.
	UsageEverySession bool `json:"usageEverySession"`
	Pets              bool `json:"pets"` // Agent pets: every agent gets a pet that eats its tokens
	// The pets' levels (config.json "pets": {"firstLevel", "step"}): the
	// tokens for level 1, and how many times that each level after needs
	// of the one before.
	PetFirstLevel int64   `json:"petFirstLevel"`
	PetStep       float64 `json:"petStep"`

	// Network: paired phones may connect over the network
	// (config.json deviceAddr). NetworkRunning is what this run of the
	// service does: a change applies when it restarts.
	Network        bool `json:"network"`
	NetworkRunning bool `json:"networkRunning"`

	// Magic: the magic trick (off by default). The giver and the receiver
	// are device names (/admin/v1/devices; the receiver needs "motion").
	Magic devices.Magic `json:"magic"`

	// CPUGuard: what the deck does when the computer is busy (cpuguard).
	CPUGuard cpuguard.Setting `json:"cpuGuard"`

	CLI CLIState `json:"cli"`
}

// CLIState: whether the agentctl command is there for terminals.
type CLIState struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path,omitempty"`
	CanChange bool   `json:"canChange"` // this service can add or remove its link
}

func (a *Admin) SettingsNow() Settings {
	cfg := a.readConfig()
	var s Settings
	if a.Login != nil {
		reg := a.Login.Registration()
		on := reg.Registered
		s.StartAtLogin, s.LoginKind, s.LoginNote = &on, reg.Kind, reg.Note
	}
	s.Notifications = str(cfg, "notifications", NotifyAttention)
	s.Sound = boolean(cfg, "sound", false)
	s.Restore = str(cfg, "restore", RestoreAsk)
	if s.Restore != RestoreAuto {
		s.Restore = RestoreAsk
	}
	if s.Sessions = str(cfg, "sessions", SessionsPick); s.Sessions != SessionsAuto {
		s.Sessions = SessionsPick
	}
	s.UsageEverySession = boolean(cfg, "usageEverySession", false)
	pc := pets.ConfigOf(cfg["pets"])
	s.Pets, s.PetFirstLevel, s.PetStep = pc.On, pc.FirstLevel, pc.Step
	s.CPUGuard = cpuguard.FromConfig(cfg["cpuGuard"])
	s.Network = str(cfg, "deviceAddr", ":7341") != ""
	s.NetworkRunning = a.NetworkOn
	s.CLI = a.cliState()
	if a.Devices != nil {
		s.Magic = a.Devices.Settings().Magic.WithDefaults()
	}
	return s
}

func (a *Admin) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.SettingsNow())
}

// SettingsPatch is PATCH /admin/v1/settings: only the keys given change.
type SettingsPatch struct {
	StartAtLogin      *bool          `json:"startAtLogin"`
	Notifications     *string        `json:"notifications"`
	Sound             *bool          `json:"sound"`
	Restore           *string        `json:"restore"`
	Sessions          *string        `json:"sessions"`
	UsageEverySession *bool          `json:"usageEverySession"`
	Pets              *bool          `json:"pets"`
	PetFirstLevel     *int64         `json:"petFirstLevel"`
	PetStep           *float64       `json:"petStep"`
	Network           *bool          `json:"network"`
	Magic             *devices.Magic `json:"magic"` // the whole setting
	// CPUGuard: the keys given change ({"hold": false}), the others stay.
	CPUGuard json.RawMessage `json:"cpuGuard"`
}

func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

func (a *Admin) patchSettings(w http.ResponseWriter, r *http.Request) {
	var p SettingsPatch
	if err := readBody(r, 16384, &p); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	switch {
	case p.Notifications != nil && !oneOf(*p.Notifications, NotifyOff, NotifyAttention, NotifyFinished):
		writeErr(w, http.StatusBadRequest, `notifications must be "off", "attention" or "finished"`)
		return
	case p.Restore != nil && !oneOf(*p.Restore, RestoreAsk, RestoreAuto):
		writeErr(w, http.StatusBadRequest, `restore must be "ask" or "auto"`)
		return
	case p.Sessions != nil && !oneOf(*p.Sessions, SessionsPick, SessionsAuto):
		writeErr(w, http.StatusBadRequest, `sessions must be "pick" or "auto"`)
		return
	case p.UsageEverySession != nil && a.UsageEverySession == nil:
		writeErr(w, http.StatusNotImplemented, "reporting usage from every session is not available here")
		return
	case p.StartAtLogin != nil && a.Login == nil:
		writeErr(w, http.StatusNotImplemented, "starting at login is not available on this platform")
		return
	}
	petLevels := p.PetFirstLevel != nil || p.PetStep != nil
	if petLevels {
		c := pets.Defaults()
		if p.PetFirstLevel != nil {
			c.FirstLevel = *p.PetFirstLevel
		}
		if p.PetStep != nil {
			c.Step = *p.PetStep
		}
		if err := c.Check(); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if p.Magic != nil {
		if a.Devices == nil {
			writeErr(w, http.StatusServiceUnavailable, "no device registry here")
			return
		}
		if err := a.Devices.SetMagic(*p.Magic); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if a.MagicChanged != nil {
			a.MagicChanged() // the screens learn their new part (or that it is off)
		}
	}
	var guard *cpuguard.Setting
	if len(p.CPUGuard) > 0 && string(p.CPUGuard) != "null" {
		g, err := cpuguard.Patch(cpuguard.FromConfig(a.readConfig()["cpuGuard"]), p.CPUGuard, time.Now())
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		guard = &g
	}
	err := a.editConfig(func(cfg map[string]any) error {
		if guard != nil {
			cfg["cpuGuard"] = *guard
		}
		if p.Notifications != nil {
			cfg["notifications"] = *p.Notifications
		}
		if p.Sound != nil {
			cfg["sound"] = *p.Sound
		}
		if p.Restore != nil {
			cfg["restore"] = *p.Restore
		}
		if p.Sessions != nil {
			cfg["sessions"] = *p.Sessions
		}
		if p.UsageEverySession != nil {
			cfg["usageEverySession"] = *p.UsageEverySession
		}
		if p.Pets != nil || petLevels {
			// Written as {"on", "firstLevel", "step"}; an older "pets": true reads the same.
			c := pets.Stored(cfg["pets"]) // keeps a stored "off" while pets are always on
			if p.Pets != nil {
				c.On = *p.Pets
			}
			if p.PetFirstLevel != nil {
				c.FirstLevel = *p.PetFirstLevel
			}
			if p.PetStep != nil {
				c.Step = *p.PetStep
			}
			cfg["pets"] = c
		}
		if p.Network != nil {
			if *p.Network {
				cfg["deviceAddr"] = ":7341"
			} else {
				cfg["deviceAddr"] = ""
			}
		}
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if (p.Pets != nil || petLevels) && a.Store != nil {
		a.Store.Touch() // the screens draw the pets, or stop drawing them, or the new levels
	}
	if guard != nil && a.Guard != nil {
		a.Guard.Set(*guard) // applies at once
	}
	res := map[string]any{}
	if p.UsageEverySession != nil {
		if err := a.UsageEverySession(*p.UsageEverySession); err != nil {
			res["message"] = "Some Claude settings couldn't be changed: " + err.Error()
		}
	}
	if p.StartAtLogin != nil {
		reg := a.Login.Registration()
		if *p.StartAtLogin != reg.Registered || (*p.StartAtLogin && reg.Note != "") {
			// Both restart or stop this very service, so they run after the answer.
			if *p.StartAtLogin {
				res["message"] = "The service now starts when you log in. It restarts to apply this."
				a.later(func() error { return a.Login.Install(io.Discard) })
			} else {
				res["message"] = "The service no longer starts when you log in. It stops now: start it again with brew services start agents-deck or agentctl serve."
				a.later(func() error { return a.Login.Uninstall(io.Discard) })
			}
		}
	}
	res["settings"] = a.SettingsNow()
	if s := res["settings"].(Settings); s.Network != s.NetworkRunning {
		res["restartNeeded"] = true
	}
	writeJSON(w, http.StatusOK, res)
}

// later runs fn a moment after the answer went out: it may restart or stop
// this service.
func (a *Admin) later(fn func() error) {
	go func() {
		time.Sleep(400 * time.Millisecond)
		if err := fn(); err != nil {
			log.Printf("settings: %v", err)
		}
	}()
}

// restart: POST /admin/v1/restart, through what starts it at login.
func (a *Admin) restart(w http.ResponseWriter, r *http.Request) {
	if a.Demo {
		writeErr(w, http.StatusConflict, "demo mode: the service isn't restarted")
		return
	}
	if a.Login == nil {
		writeErr(w, http.StatusNotImplemented, "this platform has no service manager: stop agentctl serve and start it again")
		return
	}
	reg := a.Login.Registration()
	if !reg.Registered || reg.Note != "" {
		writeErr(w, http.StatusConflict, "the service isn't set to start at login, so it can't restart itself: turn on Start when I log in, or stop agentctl serve and start it again")
		return
	}
	log.Printf("restart asked from Settings")
	a.later(func() error { return a.Login.Install(io.Discard) })
	writeJSON(w, http.StatusAccepted, map[string]string{"message": "The service restarts now. Agents keep running; phones reconnect in a few seconds."})
}

// ---- the agentctl command for terminals ------------------------------------------

func (a *Admin) cliLink() string {
	if a.CLIDir == "" {
		return ""
	}
	name := "agentctl"
	if runtime.GOOS == "windows" {
		return ""
	}
	return filepath.Join(a.CLIDir, name)
}

func (a *Admin) cliState() CLIState {
	st := CLIState{}
	link := a.cliLink()
	if p, err := exec.LookPath("agentctl"); err == nil {
		st.Installed, st.Path = true, p
	}
	if link != "" && a.Exe != "" {
		if t, err := os.Readlink(link); err == nil {
			st.Installed, st.Path = true, link
			st.CanChange = t == a.Exe
		} else if _, err := os.Lstat(link); errors.Is(err, os.ErrNotExist) {
			st.CanChange = true
		}
	}
	return st
}

// cli: POST /admin/v1/cli {"installed": true|false} adds or removes the link
// to this agentctl in CLIDir. It never removes a file it didn't make.
func (a *Admin) cli(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Installed *bool `json:"installed"`
	}
	if err := readBody(r, 1024, &b); err != nil || b.Installed == nil {
		writeErr(w, http.StatusBadRequest, `body must be {"installed": true|false}`)
		return
	}
	link := a.cliLink()
	if link == "" || a.Exe == "" {
		writeErr(w, http.StatusNotImplemented, "the installer put agentctl in place; it can't be changed from here")
		return
	}
	if *b.Installed {
		if t, err := os.Readlink(link); err == nil && t == a.Exe {
			writeJSON(w, http.StatusOK, a.cliState())
			return
		}
		if _, err := os.Lstat(link); err == nil {
			writeErr(w, http.StatusConflict, link+" is already there and isn't this agentctl: remove it first")
			return
		}
		if err := os.MkdirAll(a.CLIDir, 0o755); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := os.Symlink(a.Exe, link); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		t, err := os.Readlink(link)
		if err != nil {
			writeJSON(w, http.StatusOK, a.cliState())
			return
		}
		if t != a.Exe {
			writeErr(w, http.StatusConflict, link+" points to another agentctl: it stays")
			return
		}
		if err := os.Remove(link); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, a.cliState())
}

// openData: POST /admin/v1/open-data-folder shows the service's folder (its
// log and settings) in the file manager on this computer.
func (a *Admin) openData(w http.ResponseWriter, r *http.Request) {
	if a.Open == nil {
		writeErr(w, http.StatusNotImplemented, "can't open folders here: the log is "+a.LogFile)
		return
	}
	if err := a.Open(a.DataDir); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pair: POST /admin/v1/pair {"name", "scope"}: a one-time code a phone or
// panel trades for its own certificate on the network listener.
func (a *Admin) pair(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := readBody(r, 4096, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if b.Scope == "" {
		b.Scope = string(devices.View)
	}
	sc, err := devices.ParseScope(b.Scope)
	if err == nil {
		err = devices.ValidName(b.Name)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	url, ca := "", ""
	if a.PairInfo != nil {
		url, ca = a.PairInfo()
	}
	if url == "" || a.Devices == nil {
		writeErr(w, http.StatusConflict, "devices can't connect over the network: turn on Let paired devices connect over the network, then restart the service")
		return
	}
	code := devices.NewShortCode()
	if err := a.Devices.NewPairingCode(b.Name, sc, code); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	shown := code[:4] + "-" + code[4:]
	res := map[string]string{"name": b.Name, "scope": string(sc), "code": shown, "url": url, "ca": ca,
		"expires": time.Now().Add(devices.PairingCodeTTL).UTC().Format(time.RFC3339)}
	if a.PairPage != nil {
		// The phone page with the code in it, and its QR code to scan.
		res["page"] = a.PairPage() + "#code=" + shown
		if svg, err := qrtext.SVG(res["page"]); err == nil {
			res["qr"] = svg
		}
	}
	writeJSON(w, http.StatusOK, res)
}
