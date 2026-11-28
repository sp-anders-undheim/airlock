package auth

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Minimal JOSE support for OIDC ID tokens (standard library only, B3): JWKS parsing and JWS (compact) signature
// verification for RS256/384/512 and ES256/384. "none" and HMAC algorithms are refused.

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

var b64 = base64.RawURLEncoding

func decodeB64(s string) ([]byte, error) { return b64.DecodeString(strings.TrimRight(s, "=")) }

// parseJWKS returns the usable signing keys by kid (keys without kid get "").
func parseJWKS(body []byte) (map[string]crypto.PublicKey, error) {
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, fmt.Errorf("jwks: %w", err)
	}
	out := map[string]crypto.PublicKey{}
	for _, k := range set.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		switch k.Kty {
		case "RSA":
			n, err1 := decodeB64(k.N)
			e, err2 := decodeB64(k.E)
			if err1 != nil || err2 != nil || len(e) == 0 || len(e) > 4 {
				continue
			}
			pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
			if pub.N.BitLen() < 2048 {
				continue
			}
			out[k.Kid] = pub
		case "EC":
			var curve elliptic.Curve
			var ec ecdh.Curve
			switch k.Crv {
			case "P-256":
				curve, ec = elliptic.P256(), ecdh.P256()
			case "P-384":
				curve, ec = elliptic.P384(), ecdh.P384()
			default:
				continue
			}
			x, err1 := decodeB64(k.X)
			y, err2 := decodeB64(k.Y)
			size := (curve.Params().BitSize + 7) / 8
			if err1 != nil || err2 != nil || len(x) != size || len(y) != size {
				continue
			}
			// crypto/ecdh validates that the point is on the curve.
			if _, err := ec.NewPublicKey(append(append([]byte{4}, x...), y...)); err != nil {
				continue
			}
			out[k.Kid] = &ecdsa.PublicKey{Curve: curve, X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
		}
	}
	return out, nil
}

type jwsHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

// splitJWS decodes a compact JWS without verifying it.
func splitJWS(raw string) (hdr jwsHeader, payload, signingInput, sig []byte, err error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return hdr, nil, nil, nil, errors.New("not a compact JWS")
	}
	h, err := decodeB64(parts[0])
	if err != nil {
		return hdr, nil, nil, nil, errors.New("bad header encoding")
	}
	if err := json.Unmarshal(h, &hdr); err != nil {
		return hdr, nil, nil, nil, errors.New("bad header")
	}
	if payload, err = decodeB64(parts[1]); err != nil {
		return hdr, nil, nil, nil, errors.New("bad payload encoding")
	}
	if sig, err = decodeB64(parts[2]); err != nil {
		return hdr, nil, nil, nil, errors.New("bad signature encoding")
	}
	return hdr, payload, []byte(parts[0] + "." + parts[1]), sig, nil
}

// verifySig checks a JWS signature with key for alg.
func verifySig(alg string, key crypto.PublicKey, input, sig []byte) error {
	var h crypto.Hash
	var digest []byte
	switch alg {
	case "RS256", "ES256":
		d := sha256.Sum256(input)
		h, digest = crypto.SHA256, d[:]
	case "RS384", "ES384":
		d := sha512.Sum384(input)
		h, digest = crypto.SHA384, d[:]
	case "RS512":
		d := sha512.Sum512(input)
		h, digest = crypto.SHA512, d[:]
	default:
		return fmt.Errorf("algorithm %q not allowed", alg)
	}
	switch k := key.(type) {
	case *rsa.PublicKey:
		if alg[0] != 'R' {
			return errors.New("key type does not match the algorithm")
		}
		return rsa.VerifyPKCS1v15(k, h, digest, sig)
	case *ecdsa.PublicKey:
		size := (k.Curve.Params().BitSize + 7) / 8
		if alg[0] != 'E' || (alg == "ES256") != (k.Curve == elliptic.P256()) || len(sig) != 2*size {
			return errors.New("key or signature does not match the algorithm")
		}
		r, s := new(big.Int).SetBytes(sig[:size]), new(big.Int).SetBytes(sig[size:])
		if !ecdsa.Verify(k, digest, r, s) {
			return errors.New("bad signature")
		}
		return nil
	}
	return errors.New("unsupported key type")
}

// idClaims are the ID token claims Airlock checks.
type idClaims map[string]any

func (c idClaims) str(k string) string {
	s, _ := c[k].(string)
	return s
}

func (c idClaims) time(k string) (time.Time, bool) {
	switch v := c[k].(type) {
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return time.Time{}, false
		}
		return time.Unix(int64(f), 0), true
	case float64:
		return time.Unix(int64(v), 0), true
	}
	return time.Time{}, false
}

func (c idClaims) audiences() []string {
	switch v := c["aud"].(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, a := range v {
			if s, ok := a.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func parseClaims(payload []byte) (idClaims, error) {
	dec := json.NewDecoder(strings.NewReader(string(payload)))
	dec.UseNumber()
	var c idClaims
	if err := dec.Decode(&c); err != nil {
		return nil, errors.New("bad claims")
	}
	return c, nil
}

// clockSkew is the tolerance for exp, iat and auth_time.
const clockSkew = 60 * time.Second

// maxTokenAge bounds how old an ID token's iat may be when it is presented.
const maxTokenAge = 10 * time.Minute

// checkClaims validates the standard ID token claims (OIDC Core §3.1.3.7).
func checkClaims(c idClaims, issuer, clientID, nonce string, now, minAuthTime time.Time) error {
	if c.str("iss") != issuer {
		return fmt.Errorf("issuer %q does not match", c.str("iss"))
	}
	aud := c.audiences()
	found := false
	for _, a := range aud {
		found = found || a == clientID
	}
	if !found {
		return errors.New("audience does not contain the client ID")
	}
	if azp := c.str("azp"); (len(aud) > 1 || azp != "") && azp != clientID {
		return errors.New("azp does not match the client ID")
	}
	exp, ok := c.time("exp")
	if !ok || !now.Before(exp.Add(clockSkew)) {
		return errors.New("token expired")
	}
	iat, ok := c.time("iat")
	if !ok || iat.After(now.Add(clockSkew)) || now.Sub(iat) > maxTokenAge {
		return errors.New("iat missing or out of range")
	}
	if nonce == "" || c.str("nonce") != nonce {
		return errors.New("nonce does not match")
	}
	if !minAuthTime.IsZero() {
		at, ok := c.time("auth_time")
		if !ok || at.Before(minAuthTime.Add(-clockSkew/2)) {
			return errAuthTime
		}
	}
	return nil
}

var errAuthTime = errors.New("auth_time missing or before the step-up started")
