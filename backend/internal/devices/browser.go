package devices

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// codeAlphabet: letters and digits that can't be mistaken for each other
// (no 0/O, 1/I/L).
const codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// MaxCodeMisses wrong codes in a row throw away every pairing code waiting.
const MaxCodeMisses = 10

// NewShortCode is a one-time pairing code of 8 characters from codeAlphabet
// (31^8, about 8.5e11), easy to type on a phone: shown as XXXX-XXXX.
func NewShortCode() string {
	b := make([]byte, 8)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		if err != nil {
			panic(err)
		}
		b[i] = codeAlphabet[n.Int64()]
	}
	return string(b)
}

// NormalizeCode is a typed code as stored: upper case, letters and digits only.
func NormalizeCode(s string) string {
	var b strings.Builder
	for _, c := range strings.ToUpper(s) {
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		}
	}
	return b.String()
}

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
