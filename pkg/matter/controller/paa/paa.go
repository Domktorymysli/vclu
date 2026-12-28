// Package paa holds the production Matter PAA trust roots: a snapshot of every approved
// root certificate of the CSA DCL main net, embedded, and a fetch for an optional refresh.
// Test PAAs are never part of it.
package paa

import (
	"bytes"
	"context"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Domktorymysli/vclu-loom/cert"
)

// DefaultBase is the CSA DCL main net REST endpoint.
const DefaultBase = "https://on.dcl.csa-iot.org"

const (
	maxListBody = 1 << 20
	maxCertBody = 64 << 10
	maxCerts    = 2000
	datePrefix  = "# Snapshot: "
)

// ErrNone is returned when a download yields no valid PAA.
var ErrNone = errors.New("paa: no valid PAA")

//go:embed dcl-paa.pem
var embedded []byte

var (
	once     sync.Once
	embStore cert.PAAStore
	embCount int
	embErr   error
)

// Embedded returns the PAAs of the embedded DCL snapshot; parsed once.
func Embedded() (cert.PAAStore, error) {
	once.Do(func() { embStore, embCount, embErr = Parse(embedded) })
	if embErr != nil {
		return nil, embErr
	}
	return Merge(embStore, nil), nil
}

// EmbeddedCount is the number of PAAs in the embedded snapshot.
func EmbeddedCount() int {
	_, _ = Embedded()
	return embCount
}

// SnapshotDate is the date of the embedded snapshot, from its header.
func SnapshotDate() string {
	for _, l := range strings.Split(string(embedded), "\n") {
		if d, ok := strings.CutPrefix(l, datePrefix); ok {
			return strings.TrimSpace(d)
		}
	}
	return ""
}

// Parse loads every certificate of a PEM bundle into a store and returns it with its size.
// Text outside PEM blocks is ignored; any block that is not a valid PAA is an error.
func Parse(b []byte) (cert.PAAStore, int, error) {
	s := cert.PAAStore{}
	for {
		var blk *pem.Block
		blk, b = pem.Decode(b)
		if blk == nil {
			break
		}
		if blk.Type != "CERTIFICATE" {
			continue
		}
		if err := s.Add(blk.Bytes); err != nil {
			return nil, 0, fmt.Errorf("paa: block %d: %w", len(s)+1, err)
		}
	}
	return s, len(s), nil
}

// Bundle writes ders as a PEM bundle, sorted by SKID and deduplicated, with a header
// naming the source and the snapshot date.
func Bundle(ders [][]byte, source, date string) []byte {
	ders = sorted(ders)
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# Matter PAA trust roots: approved root certificates of the CSA DCL\n")
	fmt.Fprintf(&buf, "# Source: %s/dcl/pki/root-certificates\n", source)
	fmt.Fprintf(&buf, "%s%s\n", datePrefix, date)
	fmt.Fprintf(&buf, "# Count: %d\n", len(ders))
	fmt.Fprintf(&buf, "# Regenerate: go run ./tools/dclpaa\n")
	for _, d := range ders {
		if a, err := cert.ParseAttestationCert(d); err == nil {
			fmt.Fprintf(&buf, "\n# %s\n", label(a))
		}
		_ = pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: d})
	}
	return buf.Bytes()
}

// label names a PAA in the bundle: CN, O, VID when scoped, SKID.
func label(a *cert.AttestationCert) string {
	n := a.X509.Subject.CommonName
	if o := a.X509.Subject.Organization; len(o) > 0 {
		n += ", " + o[0]
	}
	if a.HasVendorID {
		n += fmt.Sprintf(", VID 0x%04X", a.VendorID)
	}
	return n + ", SKID " + strings.ToUpper(hex.EncodeToString(a.X509.SubjectKeyId))
}

// Merge returns a new store with the PAAs of a and b; a wins on a shared SKID.
func Merge(a, b cert.PAAStore) cert.PAAStore {
	s := make(cert.PAAStore, len(a)+len(b))
	for k, v := range b {
		s[k] = v
	}
	for k, v := range a {
		s[k] = v
	}
	return s
}

// sorted dedupes ders by SKID (the later notAfter wins) and sorts them by SKID hex.
func sorted(ders [][]byte) [][]byte {
	by := map[string]*x509.Certificate{}
	for _, d := range ders {
		c, err := x509.ParseCertificate(d)
		if err != nil {
			continue
		}
		k := hex.EncodeToString(c.SubjectKeyId)
		if o, ok := by[k]; ok && (o.NotAfter.After(c.NotAfter) ||
			(o.NotAfter.Equal(c.NotAfter) && bytes.Compare(o.Raw, c.Raw) <= 0)) {
			continue
		}
		by[k] = c
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][]byte, len(keys))
	for i, k := range keys {
		out[i] = by[k].Raw
	}
	return out
}

type rootList struct {
	Approved struct {
		Certs []struct {
			Subject      string `json:"subject"`
			SubjectKeyID string `json:"subjectKeyId"`
		} `json:"certs"`
	} `json:"approvedRootCertificates"`
}

type certList struct {
	Approved struct {
		Certs []struct {
			PEM    string `json:"pemCert"`
			IsRoot bool   `json:"isRoot"`
			Type   string `json:"certificateType"`
		} `json:"certs"`
	} `json:"approvedCertificates"`
}

// Fetch downloads every approved DCL root certificate that is a valid PAA, sorted by SKID and
// deduplicated. Certificates that fail validation are skipped; transport errors fail the fetch.
func Fetch(ctx context.Context, c *http.Client, base string) ([][]byte, error) {
	base = strings.TrimRight(base, "/")
	if err := checkBase(base); err != nil {
		return nil, err
	}
	if c == nil {
		c = http.DefaultClient
	}
	var roots rootList
	body, err := get(ctx, c, base+"/dcl/pki/root-certificates", maxListBody)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, &roots); err != nil {
		return nil, fmt.Errorf("paa: root list: %w", err)
	}
	if len(roots.Approved.Certs) > maxCerts {
		return nil, fmt.Errorf("paa: %d roots, limit %d", len(roots.Approved.Certs), maxCerts)
	}
	var ders [][]byte
	for _, r := range roots.Approved.Certs {
		u := base + "/dcl/pki/certificates/" + url.PathEscape(r.Subject) + "/" + url.PathEscape(r.SubjectKeyID)
		body, err := get(ctx, c, u, maxCertBody)
		if errors.Is(err, errTooLarge) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var cl certList
		if json.Unmarshal(body, &cl) != nil {
			continue
		}
		for _, e := range cl.Approved.Certs {
			if d := valid(e.PEM, e.IsRoot, e.Type); d != nil {
				ders = append(ders, d)
			}
		}
	}
	ders = sorted(ders)
	if len(ders) == 0 {
		return nil, ErrNone
	}
	return ders, nil
}

// valid returns the DER of a self-signed CA root that loom accepts as a PAA, or nil.
func valid(p string, isRoot bool, typ string) []byte {
	if !isRoot || (typ != "" && typ != "DeviceAttestationPKI") {
		return nil
	}
	blk, _ := pem.Decode([]byte(p))
	if blk == nil || blk.Type != "CERTIFICATE" {
		return nil
	}
	c, err := x509.ParseCertificate(blk.Bytes)
	if err != nil || !c.BasicConstraintsValid || !c.IsCA ||
		!bytes.Equal(c.RawIssuer, c.RawSubject) || c.CheckSignatureFrom(c) != nil {
		return nil
	}
	if (cert.PAAStore{}).Add(blk.Bytes) != nil {
		return nil
	}
	return blk.Bytes
}

var errTooLarge = errors.New("paa: response too large")

func get(ctx context.Context, c *http.Client, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("paa: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("paa: %s: HTTP %s", u, strconv.Itoa(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("paa: %w", err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%w: %s", errTooLarge, u)
	}
	return b, nil
}

// checkBase allows https, and http only to a loopback host (tests).
func checkBase(base string) error {
	u, err := url.Parse(base)
	if err != nil {
		return fmt.Errorf("paa: base: %w", err)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		h := u.Hostname()
		if ip := net.ParseIP(h); h == "localhost" || (ip != nil && ip.IsLoopback()) {
			return nil
		}
	}
	return fmt.Errorf("paa: base %q is not https", base)
}
