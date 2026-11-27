package service

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// BrewFormula is the formula's name: `brew services start agents-deck`.
const BrewFormula = "agents-deck"

// Brew runs the service with `brew services` (a LaunchAgent that Homebrew
// writes, sh.brew.agents-deck): used when this agentctl was installed
// by Homebrew, so the deck never has two LaunchAgents of its own.
type Brew struct {
	Brew string // the brew command (BrewFor)
	Home string // the user's home folder
	// Run runs a command and returns its combined output (Exec).
	Run func(name string, args ...string) ([]byte, error)
}

// BrewFor is the brew that installed exe (…/Cellar/agents-deck/<v>/bin/agentctl
// under Homebrew's prefix), or "" when exe isn't Homebrew's.
func BrewFor(exe string) string {
	i := strings.Index(exe, "/Cellar/")
	if i < 0 {
		return ""
	}
	brew := filepath.Join(exe[:i], "bin", "brew")
	if _, err := os.Stat(brew); err != nil {
		return ""
	}
	return brew
}

// plist is the LaunchAgent brew services wrote: sh.brew.<formula> from
// Homebrew 5 on, homebrew.mxcl.<formula> before.
func (b *Brew) plist() string {
	dir := filepath.Join(b.Home, "Library", "LaunchAgents")
	for _, label := range []string{"sh.brew.", "homebrew.mxcl."} {
		p := filepath.Join(dir, label+BrewFormula+".plist")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join(dir, "sh.brew."+BrewFormula+".plist")
}

func (b *Brew) services(out io.Writer, verb string) error {
	o, err := b.Run(b.Brew, "services", verb, BrewFormula)
	if err != nil {
		return fmt.Errorf("brew services %s %s: %v: %s", verb, BrewFormula, err, strings.TrimSpace(string(o)))
	}
	fmt.Fprint(out, string(o))
	return nil
}

// Install starts the service at login and now (restarts it when it runs, so
// a new version takes over).
func (b *Brew) Install(out io.Writer) error { return b.services(out, "restart") }

// Uninstall stops it and no longer starts it at login.
func (b *Brew) Uninstall(out io.Writer) error { return b.services(out, "stop") }

func (b *Brew) Registration() Registration {
	_, err := os.Stat(b.plist())
	return Registration{Kind: "brew services", Registered: err == nil, Where: b.plist()}
}
