// Package security holds the Z-Wave Security 2 (S2) cryptographic primitives:
// AES-128-CMAC (RFC 4493), AES-CCM with a 13-byte nonce and 8-byte tag, CTR_DRBG
// (AES-128, no derivation function, NIST SP 800-90A), the S2 key derivations
// (CKDF-TempExtract/TempExpand, CKDF-NetworkKeyExpand), X25519 key agreement with
// DSK/PIN helpers, and SPAN nonce generation. It holds no protocol state machine.
//
// Key material (Key, SharedSecret, PersonalizationString, PrivateKey, CTRDRBG, SPAN)
// prints as "[redacted]" with every fmt verb and in slog, and refuses JSON encoding.
// Persist keys explicitly through Key.Bytes and KeyFromBytes.
//
// Main entry points:
//
//	k, _ := GenerateNetworkKey()            // once per key class
//	nk := NetworkKeyExpand(k)                // nk.CCM, nk.Personalization, nk.MPAN
//	aead := NewCCM(nk.CCM)                   // cipher.AEAD, 13-byte nonce, 8-byte tag
//	span, _ := NewSPAN(senderEI, receiverEI, nk.Personalization)
//	nonce := span.NextNonce()
//
// Bootstrapping: GenerateKeyPair, PrivateKey.SharedSecret, TempExtract (PRK from the
// shared secret and both public keys, including node first), TempExpand.
package security
