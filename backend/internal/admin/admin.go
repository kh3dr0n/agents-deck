// Package admin is the management API, /admin/v1: what the Settings page,
// and the CLI use to run this computer's deck (settings, devices, projects,
// MCP, diagnostics).
//
// It is served on the unix socket and on the loopback dashboard behind its
// login, and never on the network listener: no board or phone can reach it,
// whatever its scope (docs/protocol.md, "Management API").
package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/brushknight/agents-deck/backend/internal/cpuguard"
	"github.com/brushknight/agents-deck/backend/internal/devices"
	"github.com/brushknight/agents-deck/backend/internal/proc"
	"github.com/brushknight/agents-deck/backend/internal/service"
	"github.com/brushknight/agents-deck/backend/internal/store"
)

// Admin serves /admin/v1. Fields left nil turn their part off with a clear
// answer, so the page can say what this service can't do.
type Admin struct {
	Version  string    // this service's version
	Platform string    // GOOS/GOARCH
	Install  string    // how it was installed: "brew", "launchd" or "" (cmd/agentctl)
	Started  time.Time // when the service started
	Demo     bool      // serve --demo: a simulated fleet

	Store   *store.Store
	Devices *devices.Registry
	Config  string // config.json
	DataDir string // the service's data folder
	LogFile string // the service's log

	// PairInfo is where a new device connects: the network listener's URL
	// and the CA fingerprint ("" when the listener is off).
	PairInfo func() (url, ca string)
	// PairPage is the phone page's address on this network (a LAN address,
	// https://192.0.2.10:7341/); nil: no network listener.
	PairPage func() string

	// UsageEverySession puts the deck's status line in every Claude
	// account's settings.json, or takes it out (nil: not available here).
	UsageEverySession func(on bool) error
	// MagicChanged tells the screens the magic trick's settings changed.
	MagicChanged func()
	Login        service.Manager // start at login; nil where there is none
	// CPU: how much CPU the service and its helpers use (proc.CPUMeter).
	// nil: 404.
	CPU func() proc.CPUReport
	// CPUTop: the n biggest users of the machine's CPU (proc.TopUsers), for
	// ?top=n. nil: the report says it isn't available.
	CPUTop func(n int) proc.CPUTop
	// Guard: the CPU guard (cpuguard), its state in GET /admin/v1/system
	// and its setting in /admin/v1/settings. nil: neither.
	Guard *cpuguard.Guard
	// Slower: background mode for agents while the computer is busy
	// (Slow it, Full speed). nil: neither.
	Slower *cpuguard.Slower

	// Tokens are the MCP access tokens (mcp.go); MCPURL is where MCP clients
	// connect over HTTP (http://127.0.0.1:<port>/mcp). nil: no MCP section.
	Tokens *devices.Tokens
	MCPURL string

	// NetworkOn: the network listener runs in this process (it starts or
	// stops only with the service).
	NetworkOn bool
	// Open shows a folder in the file manager (proc.Open).
	Open func(path string) error
	// CLIDir is where "install the agentctl command" puts its link
	// (~/.local/bin); Exe is the agentctl it links to.
	CLIDir, Exe string

	// Starter starts agents in a project's folder (the live daemon); nil:
	// projects can be kept but not started (demo mode).
	Starter Starter

	cfgMu    sync.Mutex
	projects projectStore
	index    projectIndex // which project each agent is in (projectmatch.go)
	jobs     jobs
	bg       sync.WaitGroup // background work started by a request (Wait: tests)
	labels   labelBook
}

// Handler serves /admin/v1/… . The caller has already decided who may reach
// it: the unix socket, or the dashboard's session cookie.
func (a *Admin) Handler() http.Handler {
	a.jobs.init()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/v1/system", a.system)
	mux.HandleFunc("GET /admin/v1/settings", a.getSettings)
	mux.HandleFunc("PATCH /admin/v1/settings", a.patchSettings)
	mux.HandleFunc("POST /admin/v1/restart", a.restart)
	mux.HandleFunc("POST /admin/v1/cli", a.cli)
	mux.HandleFunc("POST /admin/v1/open-data-folder", a.openData)

	mux.HandleFunc("GET /admin/v1/agents", a.agents)
	mux.HandleFunc("POST /admin/v1/accounts/{name}/color", a.accountColor)
	mux.HandleFunc("POST /admin/v1/accounts/{name}/default", a.accountDefault)
	mux.HandleFunc("GET /admin/v1/projects", a.projectsList)
	mux.HandleFunc("POST /admin/v1/projects", a.projectsAdd)
	mux.HandleFunc("POST /admin/v1/projects/{name}/{action}", a.projectAction)
	mux.HandleFunc("GET /admin/v1/projects/{name}/today", a.projectToday)

	mux.HandleFunc("GET /admin/v1/devices", a.listDevices)
	mux.HandleFunc("POST /admin/v1/devices/{id}/{action}", a.deviceAction)
	mux.HandleFunc("POST /admin/v1/pair", a.pair)

	mux.HandleFunc("GET /admin/v1/jobs", a.listJobs)
	mux.HandleFunc("GET /admin/v1/jobs/{id}", a.getJob)
	mux.HandleFunc("POST /admin/v1/jobs/{id}/cancel", a.cancelJob)
	mux.HandleFunc("GET /admin/v1/events", a.events)

	mux.HandleFunc("GET /admin/v1/mcp", a.mcpInfo)
	mux.HandleFunc("POST /admin/v1/mcp/tokens", a.mcpCreate)
	mux.HandleFunc("POST /admin/v1/mcp/tokens/{name}/{action}", a.mcpAction)

	mux.HandleFunc("GET /admin/v1/diagnostics", a.diagnostics)
	mux.HandleFunc("GET /admin/v1/cpu", a.cpu)
	mux.HandleFunc("POST /admin/v1/cpu/release", a.cpuRelease)
	mux.HandleFunc("POST /admin/v1/cpu/slow/{id}", a.cpuSlow(true))
	mux.HandleFunc("POST /admin/v1/cpu/full-speed/{id}", a.cpuSlow(false))
	mux.HandleFunc("/admin/v1/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "no such call: see docs/protocol.md, Management API")
	})
	return mux
}

// ---- helpers ------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// readBody decodes an optional JSON body (empty is fine).
func readBody(r *http.Request, max int64, v any) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, max))
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return errors.New("the body is not valid JSON")
	}
	return nil
}

// background runs fn after the request that started it, counted so Wait can
// tell when it has finished.
func (a *Admin) background(fn func()) {
	a.bg.Add(1)
	go func() {
		defer a.bg.Done()
		fn()
	}()
}

// Wait waits for background work started by requests (the firmware catalog,
// an update check's download). Tests call it before their folders go.
func (a *Admin) Wait() { a.bg.Wait() }
