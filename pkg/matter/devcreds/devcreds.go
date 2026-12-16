// Package devcreds holds connectedhomeip's development attestation credentials for
// vendor 0xFFF1, product 0x8000 (src/credentials/examples, the ones the CHIP example
// apps and vclu-loom's test device use): DAC, PAI, the DAC private key and the test
// Certification Declaration. Ecosystems show a bridge on them as uncertified.
package devcreds

import (
	"embed"

	"github.com/Domktorymysli/vclu-loom/behaviors/root"
	"github.com/Domktorymysli/vclu-loom/mcrypto"
)

// Test vendor and product of the credentials (ticket #428: until certification is decided).
const (
	VendorID  = 0xFFF1
	ProductID = 0x8000
)

//go:embed fff1_8000
var files embed.FS

func read(name string) []byte {
	b, err := files.ReadFile("fff1_8000/" + name)
	if err != nil {
		panic("devcreds: missing " + name) // embedded at build time
	}
	return b
}

// Attestation returns the node's attestation material.
func Attestation() (root.Attestation, error) {
	k, err := mcrypto.NewPrivateKey(read("dac.key"))
	if err != nil {
		return root.Attestation{}, err
	}
	return root.Attestation{DAC: read("dac.der"), PAI: read("pai.der"), CD: read("cd.der"), Key: k}, nil
}
