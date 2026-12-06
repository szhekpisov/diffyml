package diffyml

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"strings"
)

// parseSinglePEMCert parses s as a single PEM-encoded X.509 certificate.
// Returns (cert, true) only if the trimmed string starts with the PEM CERTIFICATE
// header, decodes as a valid PEM block with type "CERTIFICATE", parses as a valid
// X.509 certificate, and contains no additional PEM blocks (certificate chains
// return false).
func parseSinglePEMCert(s string) (*x509.Certificate, bool) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "-----BEGIN CERTIFICATE-----") {
		return nil, false
	}
	block, rest := pem.Decode([]byte(trimmed))
	// gomutants:disable-next-line EXPRESSION_REMOVE reason="prefix check guarantees Type=CERTIFICATE when block is non-nil; this is defensive"
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, false
	}
	if strings.Contains(string(rest), "-----BEGIN CERTIFICATE-----") {
		return nil, false
	}
	return cert, true
}

// formatParsedCertificate renders an already-parsed X.509 certificate as a
// human-readable single-line summary.
func formatParsedCertificate(cert *x509.Certificate) string {
	cn := certName(cert.Subject.CommonName, cert.Subject.Organization, cert.DNSNames)
	issuer := certName(cert.Issuer.CommonName, cert.Issuer.Organization, nil)

	return fmt.Sprintf(
		"Certificate(CN=%s, Issuer=%s, Valid=%s..%s, Serial=%s)",
		cn,
		issuer,
		cert.NotBefore.UTC().Format("2006-01-02"),
		cert.NotAfter.UTC().Format("2006-01-02"),
		cert.SerialNumber.Text(16),
	)
}

// IsPEMCertificate checks if a string is a PEM-encoded X.509 certificate.
// Returns true only if the trimmed string starts with the PEM CERTIFICATE header,
// decodes as a valid PEM block with type "CERTIFICATE", parses as a valid X.509
// certificate, and contains no additional PEM blocks (certificate chains return false).
func IsPEMCertificate(s string) bool {
	_, ok := parseSinglePEMCert(s)
	return ok
}

// FormatCertificate parses a PEM-encoded certificate string and returns a
// human-readable single-line summary. Returns the original string unchanged
// if parsing fails.
func FormatCertificate(s string) string {
	cert, ok := parseSinglePEMCert(s)
	if !ok {
		return s
	}
	return formatParsedCertificate(cert)
}

// inspectCertificate replaces a single PEM certificate with its one-line summary
// when enabled. Anything else comes back untouched.
func inspectCertificate(val any, enabled bool) any {
	if !enabled {
		return val
	}
	if s, ok := val.(string); ok {
		if cert, ok := parseSinglePEMCert(s); ok {
			return formatParsedCertificate(cert)
		}
	}
	return val
}

// inspectCertificatePair replaces a modified pair of PEM certificates with their
// one-line summaries when enabled and both sides are valid single PEM certificates.
// Otherwise both values are returned untouched.
func inspectCertificatePair(from, to any, enabled bool) (any, any) {
	if !enabled {
		return from, to
	}
	fromStr, fromOk := from.(string)
	toStr, toOk := to.(string)
	if !fromOk || !toOk {
		return from, to
	}
	fromCert, ok := parseSinglePEMCert(fromStr)
	if !ok {
		return from, to
	}
	toCert, ok := parseSinglePEMCert(toStr)
	if !ok {
		return from, to
	}
	return formatParsedCertificate(fromCert), formatParsedCertificate(toCert)
}

// certName returns the common name, falling back to the first organization
// or first DNS name if the common name is empty.
func certName(commonName string, orgs []string, dnsNames []string) string {
	if commonName != "" {
		return commonName
	}
	if len(orgs) > 0 {
		return orgs[0]
	}
	if len(dnsNames) > 0 {
		return dnsNames[0]
	}
	return ""
}
