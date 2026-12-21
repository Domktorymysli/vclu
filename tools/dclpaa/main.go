// Command dclpaa regenerates the embedded Matter PAA bundle from the CSA DCL main net.
//
// Usage:
//
//	go run ./tools/dclpaa [-out pkg/matter/controller/paa/dcl-paa.pem] [-base https://on.dcl.csa-iot.org]
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/Domktorymysli/vclu/pkg/matter/controller/paa"
)

func main() {
	out := flag.String("out", "pkg/matter/controller/paa/dcl-paa.pem", "output PEM bundle")
	base := flag.String("base", paa.DefaultBase, "DCL REST endpoint")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ders, err := paa.Fetch(ctx, &http.Client{Timeout: 30 * time.Second}, *base)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dclpaa:", err)
		os.Exit(1)
	}
	b := paa.Bundle(ders, *base, time.Now().UTC().Format(time.DateOnly))
	if err := os.WriteFile(*out, b, 0o644); err != nil { //nolint:gosec // a public bundle in the repo
		fmt.Fprintln(os.Stderr, "dclpaa:", err)
		os.Exit(1)
	}
	fmt.Printf("dclpaa: %d PAAs, %d bytes -> %s\n", len(ders), len(b), *out)
}
