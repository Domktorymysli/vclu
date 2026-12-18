package matter

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Domktorymysli/vclu-loom/devcreds"
	"github.com/Domktorymysli/vclu-loom/onboarding"
	"github.com/Domktorymysli/vclu-loom/storage"
)

// keySetup holds the bridge's own identity next to the library's state; never logged.
const keySetup = "vclu.setup"

// setup is drawn once per install. The pairing code is not in it: see pairingCode.
type setup struct {
	UniqueID string `json:"uniqueId"` // Basic Information UniqueID, random
	HostName string `json:"hostName"` // mDNS host label, stable across restarts
}

func randomHex(r io.Reader, n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// loadSetup reads the stored setup or draws and stores a new one. A passcode stored by an
// earlier version is dropped from the file.
func loadSetup(st storage.Store) (setup, error) {
	var s setup
	b, err := st.Get(keySetup)
	if err == nil {
		var old struct {
			Passcode *uint32 `json:"passcode"`
		}
		if json.Unmarshal(b, &s) != nil || s.UniqueID == "" {
			return s, errors.New("matter: stored setup unreadable")
		}
		if json.Unmarshal(b, &old) == nil && old.Passcode != nil {
			return s, storeSetup(st, s)
		}
		return s, nil
	}
	if !errors.Is(err, storage.ErrNotFound) {
		return s, err
	}
	if s.UniqueID, err = randomHex(rand.Reader, 16); err != nil {
		return s, err
	}
	if s.HostName, err = randomHex(rand.Reader, 6); err != nil {
		return s, err
	}
	return s, storeSetup(st, s)
}

func storeSetup(st storage.Store, s setup) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return st.Set(keySetup, b)
}

// pairingCode is drawn for every pairing window and kept only in memory: a code once
// offered never pairs again.
type pairingCode struct {
	Passcode      uint32
	Discriminator uint16
}

func newPairingCode(r io.Reader) (pairingCode, error) {
	var c pairingCode
	var err error
	if c.Passcode, err = onboarding.RandomPasscode(r); err != nil {
		return c, err
	}
	var d [2]byte
	if _, err := io.ReadFull(r, d[:]); err != nil {
		return c, err
	}
	c.Discriminator = binary.LittleEndian.Uint16(d[:]) & 0xFFF
	return c, nil
}

// payload is the onboarding payload of the bridge's own commissioning window.
func (c pairingCode) payload() onboarding.Payload {
	return onboarding.Payload{VendorID: devcreds.VendorID, ProductID: devcreds.ProductID, Capabilities: onboarding.CapOnNetwork,
		HasCapabilities: true, Discriminator: onboarding.LongDiscriminator(c.Discriminator), Passcode: c.Passcode}
}

// codes returns the QR and manual pairing codes.
func (c pairingCode) codes() (qr, manual string, err error) {
	p := c.payload()
	if qr, err = p.QRCode(); err != nil {
		return "", "", fmt.Errorf("matter: QR code: %w", err)
	}
	if manual, err = p.ManualCode(); err != nil {
		return "", "", fmt.Errorf("matter: manual code: %w", err)
	}
	return qr, manual, nil
}
