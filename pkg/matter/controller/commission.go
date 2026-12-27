package controller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	oc "github.com/Domktorymysli/vclu-loom/clusters/operationalcredentials"
	loomctl "github.com/Domktorymysli/vclu-loom/controller"
	"github.com/Domktorymysli/vclu-loom/exchange"
	"github.com/Domktorymysli/vclu-loom/onboarding"
	"github.com/Domktorymysli/vclu-loom/securechannel"
)

// Error codes of a commissioning, stable for the clients of the API.
const (
	CodeTimeout             = "timeout"              // no answer in time
	CodeAttestationFailed   = "attestation_failed"   // not a certified device (or a test device with test devices off)
	CodeAlreadyCommissioned = "already_commissioned" // already in vclu
	CodeFabricFull          = "fabric_full"          // the device has no free place for another controller
	CodeUnreachable         = "unreachable"          // not found in pairing mode on the network
	CodeInvalidPayload      = "invalid_payload"      // not a Matter code, or the code does not match the device
	CodeBusy                = "busy"                 // another pairing is running
	CodeRateLimited         = "rate_limited"         // too many pairings in a short time
	CodeFailed              = "failed"               // anything else
)

// Codes lists every error code.
var Codes = []string{CodeTimeout, CodeAttestationFailed, CodeAlreadyCommissioned, CodeFabricFull, CodeUnreachable,
	CodeInvalidPayload, CodeBusy, CodeRateLimited, CodeFailed}

// Job states.
const (
	StatePending      = "pending"
	StateCommissioned = "commissioned"
	StateFailed       = "failed"
)

// Limits of commissioning.
const (
	CommissionTimeout = 3 * time.Minute
	maxPerHour        = 10 // started pairings per hour
	jobsKept          = 20
	jobTTL            = time.Hour
)

// Error is a refused or failed operation with its stable code.
type Error struct {
	Code string
	Err  error // for the log; never shown to a client
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Err.Error()
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

func codeErr(code string, err error) *Error { return &Error{Code: code, Err: err} }

// CodeOf is the code of err, CodeFailed when it has none.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeFailed
}

// CommissionRequest is a pairing asked by a person: a Payload, or a Passcode with the
// Address where the device waits (a phone's hand-off). Never both.
type CommissionRequest struct {
	Payload   string         // QR ("MT:...") or the 11- or 21-digit manual code; never logged or stored
	Passcode  uint32         // the setup passcode; never logged or stored
	Address   netip.AddrPort // with Passcode; a link-local one without a zone goes out on vclu's LAN interface
	VendorID  uint16         // with Passcode, 0 when unknown
	ProductID uint16         // with Passcode, 0 when unknown
	Name      string         // shown name; the object id is made from it
	Area      string         // vclu area name, as expose() takes it
	By        string         // who asked, for the log ("panel", "cloud:12")
}

// target is what the library pairs with: the code's payload, or the passcode's and its address.
func (r CommissionRequest) target() (onboarding.Payload, netip.AddrPort, error) {
	byPasscode := r.Passcode != 0 || r.Address.IsValid()
	switch {
	case r.Payload != "" && byPasscode:
		return onboarding.Payload{}, netip.AddrPort{}, codeErr(CodeInvalidPayload, errors.New("both a code and a passcode"))
	case r.Payload != "":
		p, err := ParsePayload(r.Payload)
		return p, netip.AddrPort{}, err
	case !onboarding.ValidPasscode(r.Passcode):
		return onboarding.Payload{}, netip.AddrPort{}, codeErr(CodeInvalidPayload, errors.New("invalid passcode"))
	}
	a := r.Address.Addr()
	if !r.Address.IsValid() || r.Address.Port() == 0 || a.Zone() != "" || a.IsUnspecified() || a.IsMulticast() {
		return onboarding.Payload{}, netip.AddrPort{}, codeErr(CodeInvalidPayload, errors.New("invalid address"))
	}
	return onboarding.Payload{Passcode: r.Passcode, VendorID: r.VendorID, ProductID: r.ProductID}, r.Address, nil
}

// pendingKey names the device asked for: the code as ParsePayload reads it, or the passcode
// with the address and port. A client that retries the same request gets the same key.
func (r CommissionRequest) pendingKey() string {
	if r.Payload != "" {
		return "code " + normalPayload(r.Payload)
	}
	a := netip.AddrPortFrom(r.Address.Addr().Unmap(), r.Address.Port())
	return fmt.Sprintf("passcode %d %s", r.Passcode, a)
}

// Job is one commissioning as a client follows it.
type Job struct {
	ID      string        `json:"id"`
	Status  string        `json:"status"`
	Error   *string       `json:"error"`  // a code of Codes, null unless failed
	Device  *DeviceStatus `json:"device"` // once commissioned
	Started time.Time     `json:"started"`
	Ended   *time.Time    `json:"ended,omitempty"`
}

// ParsePayload checks a pairing code: a QR code or a manual code, spaces and dashes allowed.
func ParsePayload(s string) (onboarding.Payload, error) {
	s = normalPayload(s)
	if len(s) > 512 {
		return onboarding.Payload{}, codeErr(CodeInvalidPayload, errors.New("code too long"))
	}
	ps, err := onboarding.Parse(s)
	if err != nil {
		return onboarding.Payload{}, codeErr(CodeInvalidPayload, errors.New("not a Matter code")) // the parser's text may echo digits
	}
	if len(ps) != 1 {
		return onboarding.Payload{}, codeErr(CodeInvalidPayload, errors.New("a code of several devices"))
	}
	if !onboarding.ValidPasscode(ps[0].Passcode) {
		return onboarding.Payload{}, codeErr(CodeInvalidPayload, errors.New("invalid passcode"))
	}
	return ps[0], nil
}

// normalPayload is a code without the spaces and dashes a person may type.
func normalPayload(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(strings.ToUpper(s), onboarding.QRPrefix) {
		return strings.NewReplacer(" ", "", "-", "").Replace(s)
	}
	return onboarding.QRPrefix + s[len(onboarding.QRPrefix):]
}

// classify maps the library's error to a code.
func classify(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	var ne *loomctl.NOCError
	var ce *loomctl.CommissionError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return codeErr(CodeTimeout, err)
	case errors.Is(err, loomctl.ErrUntrusted):
		return codeErr(CodeAttestationFailed, err)
	case errors.As(err, &ne) && ne.Status == oc.NodeOperationalCertStatusFabricConflict:
		return codeErr(CodeAlreadyCommissioned, err)
	case errors.As(err, &ne) && ne.Status == oc.NodeOperationalCertStatusTableFull:
		return codeErr(CodeFabricFull, err)
	case errors.As(err, &ce) && ce.Step == loomctl.StepDiscovery:
		return codeErr(CodeUnreachable, err)
	case errors.As(err, &ce) && ce.Step == loomctl.StepPASE:
		if errors.Is(err, securechannel.ErrTimeout) || errors.Is(err, exchange.ErrDeliveryFailed) {
			return codeErr(CodeUnreachable, err)
		}
		// found in pairing mode, but the passcode does not open it
		return codeErr(CodeInvalidPayload, err)
	case errors.Is(err, loomctl.ErrNotFound):
		return codeErr(CodeUnreachable, err)
	}
	return codeErr(CodeFailed, err)
}

func newJobID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
