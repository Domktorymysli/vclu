package matter

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Domktorymysli/vclu-loom/onboarding"
	"github.com/Domktorymysli/vclu-loom/storage"

	"github.com/Domktorymysli/vclu/pkg/matter/devcreds"
)

// keySetup holds the bridge's own identity next to the library's state; never logged.
const keySetup = "vclu.setup"

// setup is drawn once per install: the passcode is the pairing secret of the QR code.
type setup struct {
	Passcode      uint32 `json:"passcode"`
	Discriminator uint16 `json:"discriminator"`
	UniqueID      string `json:"uniqueId"` // Basic Information UniqueID, random
	HostName      string `json:"hostName"` // mDNS host label, stable across restarts
}

func randomHex(r io.Reader, n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// loadSetup reads the stored setup or draws and stores a new one.
func loadSetup(st storage.Store) (setup, error) {
	var s setup
	b, err := st.Get(keySetup)
	if err == nil {
		if json.Unmarshal(b, &s) == nil && onboarding.ValidPasscode(s.Passcode) && s.Discriminator <= 0xFFF && s.UniqueID != "" {
			return s, nil
		}
		return s, errors.New("matter: stored setup unreadable")
	}
	if !errors.Is(err, storage.ErrNotFound) {
		return s, err
	}
	if s.Passcode, err = onboarding.RandomPasscode(rand.Reader); err != nil {
		return s, err
	}
	var d [2]byte
	if _, err := io.ReadFull(rand.Reader, d[:]); err != nil {
		return s, err
	}
	s.Discriminator = binary.LittleEndian.Uint16(d[:]) & 0xFFF
	if s.UniqueID, err = randomHex(rand.Reader, 16); err != nil {
		return s, err
	}
	if s.HostName, err = randomHex(rand.Reader, 6); err != nil {
		return s, err
	}
	b, err = json.Marshal(s)
	if err != nil {
		return s, err
	}
	return s, st.Set(keySetup, b)
}

// payload is the onboarding payload of the bridge's own commissioning window.
func (s setup) payload() onboarding.Payload {
	return onboarding.Payload{VendorID: devcreds.VendorID, ProductID: devcreds.ProductID, Capabilities: onboarding.CapOnNetwork,
		HasCapabilities: true, Discriminator: onboarding.LongDiscriminator(s.Discriminator), Passcode: s.Passcode}
}

// codes returns the QR and manual pairing codes.
func (s setup) codes() (qr, manual string, err error) {
	p := s.payload()
	if qr, err = p.QRCode(); err != nil {
		return "", "", fmt.Errorf("matter: QR code: %w", err)
	}
	if manual, err = p.ManualCode(); err != nil {
		return "", "", fmt.Errorf("matter: manual code: %w", err)
	}
	return qr, manual, nil
}
