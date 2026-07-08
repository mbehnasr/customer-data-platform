//go:build licensegen

// Command licensegen issues signed CDP licenses. It is build-tagged so it never
// ships in the service images; run it with the issuer's private key:
//
//	go run -tags licensegen ./cmd/licensegen \
//	  -key "$LICENSE_PRIVATE_KEY" -customer "Acme" -days 365 \
//	  -features campaigns,analytics,sso,mcp -out acme.license.json
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mbehnasr/customer-data-platform/internal/license"
)

func main() {
	keyB64 := flag.String("key", os.Getenv("LICENSE_PRIVATE_KEY"), "base64 ed25519 private key (or LICENSE_PRIVATE_KEY)")
	customer := flag.String("customer", "", "licensed customer name")
	days := flag.Int("days", 365, "validity in days")
	features := flag.String("features", "campaigns,analytics,sso,mcp", "comma-separated feature list")
	maxEvents := flag.Int64("max-events-per-day", 0, "0 = unlimited")
	out := flag.String("out", "", "output path (default stdout)")
	flag.Parse()

	if *keyB64 == "" || *customer == "" {
		fmt.Fprintln(os.Stderr, "licensegen: -key and -customer are required")
		os.Exit(2)
	}
	raw, err := base64.StdEncoding.DecodeString(*keyB64)
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		fmt.Fprintln(os.Stderr, "licensegen: invalid private key")
		os.Exit(2)
	}
	claims := license.Claims{
		Customer:        *customer,
		Expiry:          time.Now().AddDate(0, 0, *days),
		Features:        strings.Split(*features, ","),
		MaxEventsPerDay: *maxEvents,
	}
	data, err := license.Sign(claims, ed25519.PrivateKey(raw))
	if err != nil {
		fmt.Fprintln(os.Stderr, "licensegen:", err)
		os.Exit(1)
	}
	if *out == "" {
		fmt.Println(string(data))
		return
	}
	if err := os.WriteFile(*out, data, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "licensegen:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "wrote %s (customer=%s, expires %s)\n", *out, *customer, claims.Expiry.Format(time.DateOnly))
}
