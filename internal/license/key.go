package license

// DefaultPublicKey is the ed25519 verification key baked into official builds.
// A self-managed customer who signs their own licenses overrides it via
// LICENSE_PUBLIC_KEY. This is a public key — safe to commit; the matching
// private key is held only by the license issuer.
const DefaultPublicKey = "wsh+Ep63ucQ4tuXva8fFT/aJWzUPuhajogjrrJ3OunU="
