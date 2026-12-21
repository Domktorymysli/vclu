package paa

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu-loom/controller"
)

// SKIDs of loom's controller/testpaa (CHIP test PAAs FFF1 and NoVID).
var testPAASKIDs = []string{
	"6afd22771f511fecbf1641976710dcdc31a1717e",
	"785ce705b86b8f4e6fc793aa60cb43ea696882d5",
}

func TestEmbedded(t *testing.T) {
	s, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if n := EmbeddedCount(); n < 50 || n != len(s) {
		t.Fatalf("embedded %d PAAs, store %d", n, len(s))
	}
	for _, k := range testPAASKIDs {
		b, _ := hex.DecodeString(k)
		if _, ok := s[string(b)]; ok {
			t.Fatalf("test PAA %s in the production set", k)
		}
	}
	if _, err := time.Parse(time.DateOnly, SnapshotDate()); err != nil {
		t.Fatalf("snapshot date %q: %v", SnapshotDate(), err)
	}
	// The DigiCert PAA is not VID-scoped; it must resolve through the TrustStore adapter.
	skid, _ := hex.DecodeString("325045193344599b4665d459fd3a15f1c116ccbd")
	if _, err := controller.StoreOf(s).PAA(skid); err != nil {
		t.Fatal(err)
	}
	s2, _ := Embedded()
	delete(s2, string(skid))
	if s3, _ := Embedded(); len(s3) != len(s) {
		t.Fatal("Embedded shares its store with callers")
	}
}

type kind int

const (
	goodPAA kind = iota
	nonCA
	pathLen0
)

func mkCert(t *testing.T, k kind, cn string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            1,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	switch k {
	case nonCA:
		tpl.IsCA, tpl.MaxPathLen, tpl.KeyUsage = false, 0, x509.KeyUsageDigitalSignature
		tpl.SubjectKeyId = bytes.Repeat([]byte{7}, 20)
	case pathLen0:
		tpl.MaxPathLen, tpl.MaxPathLenZero = 0, true
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func pemOf(der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

type entry struct {
	pem    string
	isRoot bool
	huge   bool
}

func fakeDCL(t *testing.T, entries map[string]entry) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/dcl/pki/root-certificates", func(w http.ResponseWriter, _ *http.Request) {
		var l rootList
		for k := range entries {
			l.Approved.Certs = append(l.Approved.Certs, struct {
				Subject      string `json:"subject"`
				SubjectKeyID string `json:"subjectKeyId"`
			}{"MDYx/sub+" + k, "AA:BB:" + k})
		}
		_ = json.NewEncoder(w).Encode(l)
	})
	mux.HandleFunc("/dcl/pki/certificates/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/dcl/pki/certificates/"), "/")
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		sub, _ := url.PathUnescape(parts[0])
		e, ok := entries[strings.TrimPrefix(sub, "MDYx/sub+")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if e.huge {
			_, _ = w.Write(bytes.Repeat([]byte(" "), maxCertBody+10))
			return
		}
		var cl certList
		cl.Approved.Certs = append(cl.Approved.Certs, struct {
			PEM    string `json:"pemCert"`
			IsRoot bool   `json:"isRoot"`
			Type   string `json:"certificateType"`
		}{e.pem, e.isRoot, "DeviceAttestationPKI"})
		_ = json.NewEncoder(w).Encode(cl)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestFetch(t *testing.T) {
	good := mkCert(t, goodPAA, "Good PAA")
	srv := fakeDCL(t, map[string]entry{
		"good":    {pem: pemOf(good), isRoot: true},
		"notroot": {pem: pemOf(mkCert(t, goodPAA, "Flagged non-root")), isRoot: false},
		"nonca":   {pem: pemOf(mkCert(t, nonCA, "Leaf")), isRoot: true},
		"pathlen": {pem: pemOf(mkCert(t, pathLen0, "PAI-like")), isRoot: true},
		"garbage": {pem: "-----BEGIN CERTIFICATE-----\nnope\n-----END CERTIFICATE-----", isRoot: true},
		"huge":    {pem: pemOf(good), isRoot: true, huge: true},
	})
	ders, err := Fetch(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(ders) != 1 || !bytes.Equal(ders[0], good) {
		t.Fatalf("fetched %d certs, want only the good PAA", len(ders))
	}
}

func TestFetchRefuses(t *testing.T) {
	ctx := context.Background()
	if _, err := Fetch(ctx, nil, "http://on.dcl.csa-iot.org"); err == nil {
		t.Fatal("plain http to a remote host accepted")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/dcl/pki/root-certificates", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte(" "), maxListBody+1))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if _, err := Fetch(ctx, srv.Client(), srv.URL); err == nil {
		t.Fatal("oversized root list accepted")
	}
	empty := fakeDCL(t, map[string]entry{"x": {pem: "junk", isRoot: true}})
	if _, err := Fetch(ctx, empty.Client(), empty.URL); err != ErrNone {
		t.Fatalf("err %v, want ErrNone", err)
	}
}

func TestBundleDeterministic(t *testing.T) {
	a, b := mkCert(t, goodPAA, "A"), mkCert(t, goodPAA, "B")
	x := Bundle([][]byte{a, b, a}, DefaultBase, "2026-01-02")
	y := Bundle([][]byte{b, a}, DefaultBase, "2026-01-02")
	if !bytes.Equal(x, y) {
		t.Fatal("bundle depends on input order or duplicates")
	}
	s, n, err := Parse(x)
	if err != nil || n != 2 || len(s) != 2 {
		t.Fatalf("parse: %d %v", n, err)
	}
	if !bytes.Contains(x, []byte("# Count: 2\n")) || !bytes.Contains(x, []byte("# Snapshot: 2026-01-02\n")) {
		t.Fatalf("header:\n%s", x)
	}
	if _, _, err := Parse([]byte(pemOf(mkCert(t, nonCA, "Leaf")))); err == nil {
		t.Fatal("non-CA accepted by Parse")
	}
}

func TestMerge(t *testing.T) {
	sa, _, _ := Parse(Bundle([][]byte{mkCert(t, goodPAA, "A")}, DefaultBase, "d"))
	sb, _, _ := Parse(Bundle([][]byte{mkCert(t, goodPAA, "B")}, DefaultBase, "d"))
	if m := Merge(sa, sb); len(m) != 2 || len(sa) != 1 {
		t.Fatalf("merge %d, a %d", len(m), len(sa))
	}
}
