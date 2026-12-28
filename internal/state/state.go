// Package state remembers, between one command and the next, the last payment created on
// this machine, so a person can write @last instead of pasting its id.
//
// It is kept per gateway, like the sessions: a payment exists on the gateway that created
// it. It lives in the cache directory because losing it costs nothing, and it holds an id,
// never a secret.
package state

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/rail0/cli/internal/token"
)

func lastPaymentPath(baseURL string) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(token.NormalizeBaseURL(baseURL)))
	return filepath.Join(dir, "rail0", "last-payment", hex.EncodeToString(sum[:8])), nil
}

// LastPayment is the id SaveLastPayment stored for this gateway, "" when there is none.
func LastPayment(baseURL string) string {
	path, err := lastPaymentPath(baseURL)
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SaveLastPayment records id as the last payment created on this gateway. The write goes
// through a renamed temporary file, so two commands at once leave one id or the other,
// never a mix.
func SaveLastPayment(baseURL, id string) error {
	path, err := lastPaymentPath(baseURL)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".last-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // a no-op once renamed
	if _, err := tmp.WriteString(id + "\n"); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
