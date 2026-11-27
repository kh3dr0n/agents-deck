package admin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/brushknight/agents-deck/backend/internal/devices"
)

// UseDemo turns a into the pretend deck of serve --demo: its own folder for
// settings and devices (never the real config.json or devices.json) and a
// couple of made-up paired devices. Nothing touches the network.
func UseDemo(a *Admin) error {
	dir, err := os.MkdirTemp("", "agents-deck-demo-")
	if err != nil {
		return err
	}
	a.Demo = true
	a.DataDir, a.Config = dir, filepath.Join(dir, "config.json")
	a.LogFile = filepath.Join(dir, "agentd.log")
	a.Login, a.Open, a.CLIDir = nil, nil, ""
	a.NetworkOn = true
	now := time.Now().UTC()
	devs := []devices.Device{
		{Name: "phone", Kind: devices.Browser, Scope: devices.Act, Created: now.Add(-7 * 24 * time.Hour), LastSeen: now, TokenHash: "demo"},
		{Name: "tablet", Kind: devices.Network, Scope: devices.View, Created: now.Add(-30 * 24 * time.Hour), LastSeen: now.Add(-50 * time.Hour), CertSerial: "02"},
	}
	b, _ := json.MarshalIndent(devs, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "devices.json"), b, 0o600); err != nil {
		return err
	}
	a.Devices = &devices.Registry{Path: filepath.Join(dir, "devices.json")}
	_ = a.setLabel("phone", "Phone")
	if err := os.WriteFile(a.Config, []byte("{}\n"), 0o600); err != nil {
		return err
	}
	_ = os.WriteFile(a.LogFile, []byte(strings.Join([]string{
		now.Format("2006/01/02 15:04:05") + ` agentctl demo serving web on http://127.0.0.1`,
	}, "\n")+"\n"), 0o600)
	a.PairInfo = func() (string, string) { return "https://deck.example:7341", "SHA256:demo" }
	return nil
}
