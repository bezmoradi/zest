package signin

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"
)

const (
	algorithm    = "RS256"
	rsaType      = "RSA"
	minKeyBits   = 2048
	maxKeyBits   = 8192
	minExponent  = 3
	maxExponent  = 1<<31 - 1
	clockLeeway  = time.Minute
	idTokenParts = 3
	latestExpiry = 1 << 33
)

type publishedKey struct {
	Type     string `json:"kty"`
	ID       string `json:"kid"`
	Use      string `json:"use"`
	Modulus  string `json:"n"`
	Exponent string `json:"e"`
}

type identity struct {
	Subject string
	Email   string
}

type claims struct {
	Issuer     string         `json:"iss"`
	Audience   jsontext.Value `json:"aud"`
	Authorized string         `json:"azp"`
	Subject    string         `json:"sub"`
	Email      string         `json:"email"`
	Nonce      string         `json:"nonce"`
	Expires    float64        `json:"exp"`
}

type expected struct {
	issuer string
	client string
	nonce  string
	now    time.Time
}

func checkIDToken(token string, keys []publishedKey, want expected) (identity, error) {
	parts := strings.Split(token, ".")
	if len(parts) != idTokenParts {
		return identity{}, errors.New("it isn't a signed token")
	}
	var head struct {
		Algorithm string `json:"alg"`
		KeyID     string `json:"kid"`
	}
	if err := decodePart(parts[0], &head); err != nil {
		return identity{}, errors.New("its header can't be read")
	}
	if head.Algorithm != algorithm {
		return identity{}, errors.New("it isn't signed with " + algorithm)
	}
	key, err := keyNamed(keys, head.KeyID)
	if err != nil {
		return identity{}, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return identity{}, errors.New("its signature can't be read")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], signature); err != nil {
		return identity{}, errors.New("its signature is wrong")
	}
	var c claims
	if err := decodePart(parts[1], &c); err != nil {
		return identity{}, errors.New("its claims can't be read")
	}
	switch {
	case c.Issuer != want.issuer:
		return identity{}, errors.New("another issuer made it")
	case !c.isFor(want.client):
		return identity{}, errors.New("it is for another application")
	case c.Expires <= 0 || !want.now.Before(time.Unix(int64(min(c.Expires, latestExpiry)), 0).Add(clockLeeway)):
		return identity{}, errors.New("it has expired; check this computer's clock")
	case want.nonce == "" || c.Nonce != want.nonce:
		return identity{}, errors.New("it answers another sign-in")
	case c.Subject == "":
		return identity{}, errors.New("it names no account")
	}
	return identity{Subject: c.Subject, Email: c.Email}, nil
}

func (c claims) isFor(client string) bool {
	var one string
	if json.Unmarshal(c.Audience, &one) == nil {
		return one == client && (c.Authorized == "" || c.Authorized == client)
	}
	var several []string
	if json.Unmarshal(c.Audience, &several) != nil || !slices.Contains(several, client) {
		return false
	}
	return c.Authorized == client || (len(several) == 1 && c.Authorized == "")
}

func decodePart(part string, into any) error {
	data, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

func keyNamed(keys []publishedKey, id string) (*rsa.PublicKey, error) {
	at := slices.IndexFunc(keys, func(k publishedKey) bool {
		return k.ID == id && k.Type == rsaType && (k.Use == "" || k.Use == "sig")
	})
	if at < 0 {
		return nil, errors.New("none of the published keys signed it")
	}
	modulus, merr := base64.RawURLEncoding.DecodeString(keys[at].Modulus)
	exponent, eerr := base64.RawURLEncoding.DecodeString(keys[at].Exponent)
	n, e := new(big.Int).SetBytes(modulus), new(big.Int).SetBytes(exponent)
	if merr != nil || eerr != nil || n.BitLen() < minKeyBits || n.BitLen() > maxKeyBits || !e.IsInt64() || e.Int64() < minExponent || e.Int64() > maxExponent || e.Bit(0) == 0 {
		return nil, errors.New("the published key that signed it can't be used")
	}
	return &rsa.PublicKey{N: n, E: int(e.Int64())}, nil
}
