package main

// The management API (/admin/v1, internal/admin) as the service runs it.

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/brushknight/agents-deck/backend/internal/admin"
	"github.com/brushknight/agents-deck/backend/internal/paths"
	"github.com/brushknight/agents-deck/backend/internal/proc"
	"github.com/brushknight/agents-deck/backend/internal/server"
	"github.com/brushknight/agents-deck/backend/internal/store"
)

// installKind says how this agentctl was installed: "brew" (Homebrew keeps
// it under a Cellar folder) or "" (built by hand, make install).
func installKind(self string) string {
	if strings.Contains(self, "/Cellar/") {
		return "brew"
	}
	return ""
}

// newAdmin makes the management API.
func newAdmin(st *store.Store, srv *server.Server, self, logFile string) *admin.Admin {
	if logFile == "" {
		logFile = paths.Log()
	}
	home, _ := os.UserHomeDir()
	a := &admin.Admin{
		Version: version, Platform: runtime.GOOS + "/" + runtime.GOARCH, Install: installKind(self), Started: time.Now(),
		Store: st, Devices: srv.Devices, Config: paths.Config(), DataDir: paths.Data(), LogFile: logFile,
		Open: proc.Open, Exe: self, MagicChanged: srv.MagicChanged,
		Tokens: srv.Tokens, MCPURL: "http://" + srv.LocalAddr + "/mcp",
	}
	if home != "" {
		a.CLIDir = filepath.Join(home, ".local", "bin")
	}
	if m, _, err := serviceManager(); err == nil {
		a.Login = m
	}
	return a
}

// wireAdmin connects the management API to the listeners. demo: a made-up
// settings folder and devices.
func wireAdmin(a *admin.Admin, srv *server.Server, network, demo bool) {
	a.NetworkOn = network
	a.PairInfo = func() (string, string) {
		if srv.CA == nil {
			return "", ""
		}
		return srv.DeviceURL, srv.CA.Fingerprint()
	}
	if network {
		a.PairPage = srv.PhonePage
	}
	if st, ok := srv.Ctl.(admin.Starter); ok {
		a.Starter = st // Home starts agents in a project
	}
	if demo {
		if err := admin.UseDemo(a); err != nil {
			log.Printf("settings demo: %v", err)
		}
	}
	srv.Admin = a.Handler()
}
