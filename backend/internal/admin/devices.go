package admin

import (
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/brushknight/agents-deck/backend/internal/devices"
)

// DeviceRow is one paired device in GET /admin/v1/devices: a phone's
// browser (kind browser), a panel or app with a certificate (network), or
// another machine (node).
type DeviceRow struct {
	ID         string    `json:"id"`   // its id in the registry (agentctl devices)
	Name       string    `json:"name"` // what you called it in Settings, else the id
	Kind       string    `json:"kind"` // browser | network | node
	Scope      string    `json:"scope"`
	State      string    `json:"state"` // active | revoked
	Online     bool      `json:"online"`
	Connection string    `json:"connection,omitempty"` // network, while it is seen
	LastSeen   time.Time `json:"lastSeen,omitzero"`
	Created    time.Time `json:"created"`
}

// deviceRows: every device in the registry, with whether it was seen lately.
func (a *Admin) deviceRows() []DeviceRow {
	if a.Devices == nil {
		return nil
	}
	labels := a.Labels()
	var out []DeviceRow
	for _, d := range a.Devices.List() {
		row := DeviceRow{ID: d.Name, Name: d.Name, Kind: d.Kind, Scope: string(d.Scope), LastSeen: d.LastSeen, Created: d.Created, State: "active"}
		if n := labels[d.Name]; n != "" {
			row.Name = n
		}
		if d.Revoked {
			row.State = "revoked"
		}
		if !d.Revoked && !d.LastSeen.IsZero() && time.Since(d.LastSeen) < 90*time.Second {
			row.Online, row.Connection = true, "network"
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (a *Admin) listDevices(w http.ResponseWriter, r *http.Request) {
	if a.Devices == nil {
		writeErr(w, http.StatusServiceUnavailable, "this service keeps no devices")
		return
	}
	rows := a.deviceRows()
	if rows == nil {
		rows = []DeviceRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": rows})
}

// deviceAction: POST /admin/v1/devices/{id}/{scope|rename|revoke|remove}.
func (a *Admin) deviceAction(w http.ResponseWriter, r *http.Request) {
	if a.Devices == nil {
		writeErr(w, http.StatusServiceUnavailable, "this service keeps no devices")
		return
	}
	id := r.PathValue("id")
	if _, ok := a.Devices.Get(id); !ok {
		writeErr(w, http.StatusNotFound, "no device called "+id)
		return
	}
	var err error
	switch r.PathValue("action") {
	case "revoke":
		err = a.Devices.Revoke(id)
	case "remove":
		err = a.Devices.Remove(id)
		if err == nil {
			_ = a.setLabel(id, "")
		}
	case "scope":
		var b struct {
			Scope string `json:"scope"`
		}
		if err = readBody(r, 1024, &b); err == nil {
			var sc devices.Scope
			if sc, err = devices.ParseScope(b.Scope); err == nil {
				err = a.Devices.SetScope(id, sc)
			}
		}
	case "rename":
		var b struct {
			Name string `json:"name"`
		}
		if err = readBody(r, 1024, &b); err == nil {
			if err = checkLabel(b.Name); err == nil {
				err = a.setLabel(id, strings.TrimSpace(b.Name))
			}
		}
	default:
		writeErr(w, http.StatusNotFound, "unknown action: scope, rename, revoke or remove")
		return
	}
	switch {
	case errors.Is(err, devices.ErrUnknown):
		writeErr(w, http.StatusNotFound, err.Error())
		return
	case err != nil:
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if a.Store != nil {
		a.Store.Touch() // the devices list on the dashboard
	}
	w.WriteHeader(http.StatusNoContent)
}

// checkLabel: a name for people, 1 to 40 characters, printable.
func checkLabel(s string) error {
	s = strings.TrimSpace(s)
	if s == "" || len([]rune(s)) > 40 {
		return errors.New("a name has 1 to 40 characters")
	}
	for _, c := range s {
		if !unicode.IsPrint(c) {
			return errors.New("a name can't hold control characters")
		}
	}
	return nil
}
