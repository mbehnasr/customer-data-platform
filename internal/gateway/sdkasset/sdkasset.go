// Package sdkasset embeds the built browser SDK so the gateway can serve it
// at /cdp.js — customers drop one script tag pointed at the ingest origin and
// need nothing else hosted. It also serves the WebEngage-compat facade at
// /webengage.js (migration Phase 3): a webengage-shaped global backed by the
// same SDK, so a customer migrating off WebEngage swaps one script tag and every
// existing webengage.track(...) call site keeps working. Both bundles are
// generated from sdk/js (run `task sdk:js` after changing the SDK source); they
// are committed so gateway builds stay hermetic without a Node toolchain.
package sdkasset

import (
	_ "embed"
	"net/http"
	"strconv"
)

//go:embed cdp.global.js
var bundle []byte

//go:embed webengage.global.js
var webengageBundle []byte

// Handler serves the browser SDK bundle at /cdp.js.
func Handler() http.HandlerFunc {
	return jsHandler(bundle)
}

// WebEngageHandler serves the WebEngage-compat facade at /webengage.js.
func WebEngageHandler() http.HandlerFunc {
	return jsHandler(webengageBundle)
}

// jsHandler serves a committed JS bundle with a short cache lifetime.
func jsHandler(js []byte) http.HandlerFunc {
	size := strconv.Itoa(len(js))
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Content-Length", size)
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(js)
	}
}
