package browserdata

// CertificateKey identifies one exception in a browser profile.
type CertificateKey struct {
	ProfileID      string
	BrowserProfile string
	Origin         string
	Fingerprint    string
	ErrorCode      string
}
