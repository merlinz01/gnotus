// Package password hashes passwords with Argon2id, in the PHC string format
// that argon2-cffi used in the Python version of Gnotus, with its defaults.
package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// The parameters of new hashes: argon2-cffi's defaults (RFC 9106's low-memory profile)
const (
	timeCost    = 3
	memoryCost  = 64 * 1024 // KiB
	parallelism = 4
	hashLen     = 32
	saltLen     = 16
)

var b64 = base64.RawStdEncoding

// Hash hashes a password.
func Hash(password string) string {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		panic(err)
	}
	key := argon2.IDKey([]byte(password), salt, timeCost, memoryCost, parallelism, hashLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, memoryCost, timeCost, parallelism, b64.EncodeToString(salt), b64.EncodeToString(key))
}

type params struct {
	variant      string
	version      int
	memory, time uint32
	threads      uint8
	salt, key    []byte
}

var errInvalidHash = errors.New("invalid password hash")

func parse(hash string) (*params, error) {
	parts := strings.Split(hash, "$")
	// "", variant, version, parameters, salt, key
	if len(parts) != 6 || parts[0] != "" {
		return nil, errInvalidHash
	}
	p := &params{variant: parts[1]}
	if p.variant != "argon2id" && p.variant != "argon2i" {
		return nil, errInvalidHash
	}
	if _, err := fmt.Sscanf(parts[2], "v=%d", &p.version); err != nil {
		return nil, errInvalidHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.memory, &p.time, &p.threads); err != nil {
		return nil, errInvalidHash
	}
	var err error
	if p.salt, err = b64.DecodeString(parts[4]); err != nil {
		return nil, errInvalidHash
	}
	if p.key, err = b64.DecodeString(parts[5]); err != nil || len(p.key) == 0 {
		return nil, errInvalidHash
	}
	if p.version != argon2.Version || p.time == 0 || p.threads == 0 {
		return nil, errInvalidHash
	}
	return p, nil
}

// Check reports whether the password matches the hash, and whether the hash
// should be replaced because it was made with other parameters.
func Check(hash, password string) (ok, needsRehash bool) {
	p, err := parse(hash)
	if err != nil {
		return false, false
	}
	var key []byte
	if p.variant == "argon2id" {
		key = argon2.IDKey([]byte(password), p.salt, p.time, p.memory, p.threads, uint32(len(p.key)))
	} else {
		key = argon2.Key([]byte(password), p.salt, p.time, p.memory, p.threads, uint32(len(p.key)))
	}
	if subtle.ConstantTimeCompare(key, p.key) != 1 {
		return false, false
	}
	needsRehash = p.variant != "argon2id" || p.memory != memoryCost || p.time != timeCost ||
		p.threads != parallelism || len(p.key) != hashLen || len(p.salt) != saltLen
	return true, needsRehash
}
