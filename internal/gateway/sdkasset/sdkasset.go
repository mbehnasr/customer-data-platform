// Package sdkasset embeds the built browser SDK so the gateway can serve it
// at /cdp.js — customers drop one script tag pointed at the ingest origin and
// need nothing else hosted. cdp.global.js is generated from sdk/js (run
// `task sdk:js` after changing the SDK source); it is committed so gateway
// builds stay hermetic without a Node toolchain.
package sdkasset

import (
	_ "embed"
	"net/http"
	"strconv"
)

//go:embed cdp.global.js
var bundle []byte

// Handler serves the browser SDK bundle.
func Handler() http.HandlerFunc {
	size := strconv.Itoa(len(bundle))
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Content-Length", size)
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(bundle)
	}
}
