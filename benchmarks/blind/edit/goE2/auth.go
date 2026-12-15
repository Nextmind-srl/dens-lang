package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var jwtSecret []byte

var b64 = base64.RawURLEncoding

func sign(data string) string {
	m := hmac.New(sha256.New, jwtSecret)
	m.Write([]byte(data))
	return b64.EncodeToString(m.Sum(nil))
}

func makeToken(userID int) string {
	header := b64.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, _ := json.Marshal(map[string]any{"id": userID, "exp": time.Now().Add(72 * time.Hour).Unix()})
	data := header + "." + b64.EncodeToString(payload)
	return data + "." + sign(data)
}

func parseToken(tok string) (int, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return 0, errors.New("malformed")
	}
	if subtle.ConstantTimeCompare([]byte(sign(parts[0]+"."+parts[1])), []byte(parts[2])) != 1 {
		return 0, errors.New("bad signature")
	}
	raw, err := b64.DecodeString(parts[1])
	if err != nil {
		return 0, err
	}
	var claims struct {
		ID  int   `json:"id"`
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return 0, err
	}
	if claims.Exp < time.Now().Unix() {
		return 0, errors.New("expired")
	}
	return claims.ID, nil
}

func hashPassword(salt, password string) string {
	sum := sha256.Sum256([]byte(salt + ":" + password))
	return hex.EncodeToString(sum[:])
}

func newSalt() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}
