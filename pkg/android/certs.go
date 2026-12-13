package android

import "os"

// Where Go's crypto/x509 looks on Linux (root_linux.go); one of them present means nothing to do.
var linuxCerts = []string{
	"/etc/ssl/certs/ca-certificates.crt",
	"/etc/pki/tls/certs/ca-bundle.crt",
	"/etc/ssl/ca-bundle.pem",
	"/etc/pki/tls/cacert.pem",
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem",
	"/etc/ssl/cert.pem",
	"/etc/ssl/certs",
	"/etc/pki/tls/certs",
}

const androidCerts = "/system/etc/security/cacerts"

// Certs picks what to point Go at: nothing when the user set SSL_CERT_FILE or SSL_CERT_DIR or a
// Linux path exists, else Termux's bundle, else Android's own store.
func Certs(linux []string, termuxBundle, android string) (env, path string) {
	if os.Getenv("SSL_CERT_FILE") != "" || os.Getenv("SSL_CERT_DIR") != "" {
		return "", ""
	}
	for _, p := range linux {
		if _, err := os.Stat(p); err == nil {
			return "", ""
		}
	}
	if _, err := os.Stat(termuxBundle); err == nil {
		return "SSL_CERT_FILE", termuxBundle
	}
	if _, err := os.Stat(android); err == nil {
		return "SSL_CERT_DIR", android
	}
	return "", ""
}

// The system pool is loaded on first use, so the variable must be set before any TLS connection.
func installCerts() (env, path string) {
	env, path = Certs(linuxCerts, prefix()+"/etc/tls/cert.pem", androidCerts)
	if env != "" {
		os.Setenv(env, path)
	}
	return env, path
}
