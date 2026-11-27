package devices

import (
	"crypto/subtle"
	"fmt"
	"time"
)

// AddBrowser records a browser paired with a one-time code (kind browser):
// tokenHash is the SHA-256 of the token in its cookie. Pairing a name again
// replaces its token (the old cookie stops working) and its scope. A name
// already used by another kind of device is refused.
func (r *Registry) AddBrowser(name string, scope Scope, tokenHash string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	if tokenHash == "" {
		return fmt.Errorf("no token")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	if d, ok := r.devices[name]; ok && d.Kind != Browser {
		return fmt.Errorf("%q is a %s device: pick another name", name, d.Kind)
	}
	r.devices[name] = &Device{Name: name, Kind: Browser, Scope: scope, Created: time.Now().UTC(), TokenHash: tokenHash}
	return r.save()
}

// ByToken finds the active browser device whose token hashes to tokenHash.
func (r *Registry) ByToken(tokenHash string) (Device, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	if tokenHash == "" {
		return Device{}, false
	}
	for _, d := range r.devices {
		if d.Kind == Browser && d.TokenHash != "" &&
			subtle.ConstantTimeCompare([]byte(d.TokenHash), []byte(tokenHash)) == 1 {
			return *d, d.Active()
		}
	}
	return Device{}, false
}
