package crypto

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	identityKeyFile  = "identity_p256.key"
	identityCertFile = "identity_tls.crt"
	certValidityDays = 365
)

// Identity holds the device's long-term ECDSA P-256 keypair and bound X.509 TLS certificate.
// P-256 is used so TLS 1.3 handshakes work natively across Go, Android Conscrypt/BoringSSL,
// macOS, Windows, Linux, and iOS.
type Identity struct {
	mu           sync.RWMutex
	DeviceID     string
	PublicKey    *ecdsa.PublicKey
	PrivateKey   *ecdsa.PrivateKey
	PublicKeyDER []byte
	CertSHA256   string
	TLSCert      tls.Certificate
	X509Cert     *x509.Certificate
	storageDir   string
}

// LoadOrCreateIdentity loads an existing ECDSA P-256 device identity from dataDir,
// or generates a new cryptographically random P-256 keypair and X.509 TLS certificate.
func LoadOrCreateIdentity(dataDir string) (*Identity, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create identity dir: %w", err)
	}

	keyPath := filepath.Join(dataDir, identityKeyFile)
	certPath := filepath.Join(dataDir, identityCertFile)

	privKey, err := loadECDSAPrivateKey(keyPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("load identity key: %w", err)
		}
		privKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("generate ecdsa p256 key: %w", err)
		}
		if err := saveECDSAPrivateKey(keyPath, privKey); err != nil {
			return nil, fmt.Errorf("save identity key: %w", err)
		}
	}

	pubKey := &privKey.PublicKey
	pubDER, err := x509.MarshalPKIXPublicKey(pubKey)
	if err != nil {
		return nil, fmt.Errorf("marshal public key: %w", err)
	}
	deviceID := FingerprintHexDER(pubDER)

	certPEM, err := os.ReadFile(certPath)
	var x509Cert *x509.Certificate
	if err == nil {
		x509Cert, err = parseCertPEM(certPEM)
		if err != nil || !certMatchesIdentity(x509Cert, pubKey, deviceID) || time.Until(x509Cert.NotAfter) < 15*24*time.Hour {
			x509Cert = nil
		}
	}

	if x509Cert == nil {
		certPEM, x509Cert, err = generateBoundCertificate(pubKey, privKey, deviceID)
		if err != nil {
			return nil, fmt.Errorf("generate tls certificate: %w", err)
		}
		if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
			return nil, fmt.Errorf("save tls certificate: %w", err)
		}
	}

	certHash := sha256.Sum256(x509Cert.Raw)
	tlsCert := tls.Certificate{
		Certificate: [][]byte{x509Cert.Raw},
		PrivateKey:  privKey,
		Leaf:        x509Cert,
	}

	return &Identity{
		DeviceID:     deviceID,
		PublicKey:    pubKey,
		PrivateKey:   privKey,
		PublicKeyDER: pubDER,
		CertSHA256:   hex.EncodeToString(certHash[:]),
		TLSCert:      tlsCert,
		X509Cert:     x509Cert,
		storageDir:   dataDir,
	}, nil
}

// FingerprintHexDER returns the full 256-bit SHA-256 hex fingerprint of a PKIX SPKI public key.
func FingerprintHexDER(pubDER []byte) string {
	sum := sha256.Sum256(pubDER)
	return hex.EncodeToString(sum[:])
}

// ShortFingerprint formats the first 16 hex characters in grouped uppercase blocks for UI display.
func ShortFingerprint(fp string) string {
	clean := strings.ToUpper(strings.TrimSpace(fp))
	if len(clean) < 16 {
		return clean
	}
	return fmt.Sprintf("%s · %s · %s · %s", clean[0:4], clean[4:8], clean[8:12], clean[12:16])
}

// PublicKeyBase64 returns the standard base64-encoded PKIX SPKI public key.
func (id *Identity) PublicKeyBase64() string {
	return base64.StdEncoding.EncodeToString(id.PublicKeyDER)
}

// Sign signs an arbitrary payload with the device's ECDSA P-256 private key (ASN.1 DER).
func (id *Identity) Sign(payload []byte) []byte {
	id.mu.RLock()
	defer id.mu.RUnlock()
	digest := sha256.Sum256(payload)
	sig, _ := ecdsa.SignASN1(rand.Reader, id.PrivateKey, digest[:])
	return sig
}

// VerifySignature verifies an ECDSA P-256 ASN.1 signature against a base64-encoded PKIX public key.
func VerifySignature(pubB64 string, payload, sig []byte) error {
	raw, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		return fmt.Errorf("decode public key: %w", err)
	}
	parsed, err := x509.ParsePKIXPublicKey(raw)
	if err != nil {
		return fmt.Errorf("parse public key: %w", err)
	}
	pub, ok := parsed.(*ecdsa.PublicKey)
	if !ok {
		return errors.New("public key is not ECDSA")
	}
	digest := sha256.Sum256(payload)
	if !ecdsa.VerifyASN1(pub, digest[:], sig) {
		return errors.New("ecdsa signature verification failed")
	}
	return nil
}

// DeriveSAS computes a deterministic 6-digit Short Authenticated String using HKDF-SHA256
// over both devices' fingerprints and nonces, sorted lexicographically so both peers derive
// the exact same verification code without trusting the transport channel.
func DeriveSAS(fpA, fpB, nonceA, nonceB string) (string, error) {
	a := fpA + ":" + nonceA
	b := fpB + ":" + nonceB
	if a > b {
		a, b = b, a
	}
	ikm := []byte(a + "|" + b)
	info := []byte("bridge-v1-sas-confirmation")
	derived, err := hkdf.Key(sha256.New, ikm, nil, string(info), 4)
	if err != nil {
		return "", fmt.Errorf("hkdf derive sas: %w", err)
	}
	num := (uint32(derived[0])<<24 | uint32(derived[1])<<16 | uint32(derived[2])<<8 | uint32(derived[3])) % 1000000
	return fmt.Sprintf("%06d", num), nil
}

// CertFingerprint returns the lowercase SHA-256 hex digest of a DER certificate.
func CertFingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

// ExtractDeviceIDFromCert verifies that the leaf certificate's ECDSA P-256 public key
// matches its bridge://<fp> URI SAN and returns the device fingerprint and cert SHA-256.
func ExtractDeviceIDFromCert(cert *x509.Certificate) (deviceID string, certSHA256 string, pubKeyB64 string, err error) {
	if cert == nil {
		return "", "", "", errors.New("nil certificate")
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return "", "", "", errors.New("peer certificate does not use ECDSA P-256")
	}
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", "", "", err
	}
	expectedID := FingerprintHexDER(pubDER)
	expectedURI := "bridge://" + expectedID
	foundURI := false
	for _, u := range cert.URIs {
		if u.String() == expectedURI {
			foundURI = true
			break
		}
	}
	if !foundURI {
		return "", "", "", errors.New("peer certificate missing matching bridge:// SAN URI")
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		return "", "", "", fmt.Errorf("peer certificate self-signature invalid: %w", err)
	}
	return expectedID, CertFingerprint(cert), base64.StdEncoding.EncodeToString(pubDER), nil
}

// ServerTLSConfig builds a strict TLS 1.3 server configuration with optional mTLS verification.
func (id *Identity) ServerTLSConfig() *tls.Config {
	id.mu.RLock()
	defer id.mu.RUnlock()
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{id.TLSCert},
		ClientAuth:   tls.RequestClientCert,
		CurvePreferences: []tls.CurveID{
			tls.X25519MLKEM768,
			tls.X25519,
			tls.CurveP256,
		},
	}
}

// ClientTLSConfig builds a TLS 1.3 client config pinning the peer's expected certificate SHA-256
// and/or device fingerprint.
func (id *Identity) ClientTLSConfig(expectedDeviceID, expectedCertSHA256 string) *tls.Config {
	id.mu.RLock()
	cert := id.TLSCert
	id.mu.RUnlock()

	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		Certificates:       []tls.Certificate{cert},
		InsecureSkipVerify: true, // Pin verified in VerifyPeerCertificate below.
		CurvePreferences: []tls.CurveID{
			tls.X25519MLKEM768,
			tls.X25519,
			tls.CurveP256,
		},
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("peer presented no TLS certificate")
			}
			peerCert, err := x509.ParseCertificate(rawCerts[0])
			if err != nil {
				return fmt.Errorf("parse peer certificate: %w", err)
			}
			now := time.Now()
			if now.Before(peerCert.NotBefore) || now.After(peerCert.NotAfter) {
				return errors.New("peer certificate is expired or not yet valid")
			}
			devID, certHash, _, err := ExtractDeviceIDFromCert(peerCert)
			if err != nil {
				return err
			}
			if expectedDeviceID != "" && devID != expectedDeviceID {
				return fmt.Errorf("device identity mismatch: got %s, want %s", devID, expectedDeviceID)
			}
			if expectedCertSHA256 != "" && certHash != strings.ToLower(expectedCertSHA256) {
				return fmt.Errorf("certificate pin mismatch: got %s, want %s", certHash, expectedCertSHA256)
			}
			return nil
		},
	}
}

func loadECDSAPrivateKey(path string) (*ecdsa.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("invalid PEM block in identity key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("stored key is not ECDSA")
	}
	return key, nil
}

func saveECDSAPrivateKey(path string, key *ecdsa.PrivateKey) error {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	})
	return os.WriteFile(path, pemBytes, 0o600)
}

func parseCertPEM(data []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("invalid PEM certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

func certMatchesIdentity(cert *x509.Certificate, pub *ecdsa.PublicKey, deviceID string) bool {
	devID, _, _, err := ExtractDeviceIDFromCert(cert)
	if err != nil {
		return false
	}
	certPub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return false
	}
	return devID == deviceID && certPub.Equal(pub)
}

func generateBoundCertificate(pub *ecdsa.PublicKey, priv *ecdsa.PrivateKey, deviceID string) ([]byte, *x509.Certificate, error) {
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, nil, err
	}

	uri, err := url.Parse("bridge://" + deviceID)
	if err != nil {
		return nil, nil, err
	}

	now := time.Now().UTC().Add(-5 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "Bridge Device " + deviceID[:12],
			Organization: []string{"Bridge Local Connectivity"},
		},
		NotBefore:             now,
		NotAfter:              now.Add(certValidityDays * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		URIs:                  []*url.URL{uri},
		IPAddresses:           localInterfaceIPs(),
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: der,
	})
	return pemBytes, cert, nil
}

func localInterfaceIPs() []net.IP {
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	ifaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP != nil {
				ips = append(ips, ipNet.IP)
			}
		}
	}
	return ips
}

// RandomNonceHex returns a cryptographically random hex-encoded nonce of byteLen bytes.
func RandomNonceHex(byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
