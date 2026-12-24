package auth

import (
	"crypto/sha256"
	"encoding/base64"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// pkceVerifierLength is the number of characters in a PKCE code verifier. The
// RFC 7636 minimum is 43; the generator's alphabet is alphanumeric, which is
// inside the unreserved set a verifier may use, and 43 characters carry more
// than 256 bits.
const pkceVerifierLength = 43

// GeneratePKCE returns a code verifier and its S256 code challenge. The verifier
// stays server-side with the pending flow; only the challenge travels to the
// provider in the authorize URL.
func GeneratePKCE() (string, string, error) {
	verifier, err := common.RandomString(pkceVerifierLength)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:]), nil
}
