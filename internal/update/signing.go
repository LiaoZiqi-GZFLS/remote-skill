package update

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const signatureAsset = "SHA256SUMS.txt.sig"

const releasePublicKeyBase64 = "JtFMav/J3Qx1KykRAXwkjbYQEgeCt32qD582w+OQCJk="

var releasePublicKey = mustPublicKey(releasePublicKeyBase64)

func mustPublicKey(encoded string) ed25519.PublicKey {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != ed25519.PublicKeySize {
		panic("invalid embedded rsk release public key")
	}
	return ed25519.PublicKey(key)
}

// SignatureAsset returns the detached SHA256SUMS.txt signature.
func (r *Release) SignatureAsset() (*Asset, error) {
	for i := range r.Assets {
		if r.Assets[i].Name == signatureAsset {
			return &r.Assets[i], nil
		}
	}
	return nil, fmt.Errorf("release %s has no %s", r.TagName, signatureAsset)
}

func verifyChecksumSignature(ctx context.Context, url string, sums []byte) error {
	client := &http.Client{Timeout: 30 * time.Second}
	data, err := fetchBytes(ctx, client, url, 4<<10)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return fmt.Errorf("decode %s: %w", signatureAsset, err)
	}
	if len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("%s has %d bytes, want %d", signatureAsset, len(sig), ed25519.SignatureSize)
	}
	if !ed25519.Verify(releasePublicKey, sums, sig) {
		return fmt.Errorf("%s signature verification failed", checksumAsset)
	}
	return nil
}
