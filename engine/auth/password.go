package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory         = 64 * 1024 // 64 MiB
	argonTime           = 3
	argonThreads        = 2
	argonKeyLen         = 32
	argonSaltLen        = 16
	MaxPasswordBytes    = 1024
	argonMinMemory      = 8 * 1024
	argonMaxMemory      = 256 * 1024
	argonMinTime        = 1
	argonMaxTime        = 10
	argonMinThreads     = 1
	argonMaxThreads     = 8
	argonMinSaltLen     = 16
	argonMaxSaltLen     = 64
	argonMinHashLen     = 16
	argonMaxHashLen     = 64
	maxArgonConcurrency = 3
)

// argonSem bounds concurrent Argon2id memory usage to prevent OOM DoS on login floods.
var argonSem = make(chan struct{}, maxArgonConcurrency)

// ArgonSemaphoreCap returns the configured concurrent Argon2id operation limit.
func ArgonSemaphoreCap() int { return cap(argonSem) }

func withArgonSlot(fn func()) {
	argonSem <- struct{}{}
	defer func() { <-argonSem }()
	fn()
}

// WithArgonSlot runs fn while holding one slot of the global Argon2id memory semaphore.
func WithArgonSlot(fn func()) {
	withArgonSlot(fn)
}

// HashPassword produces a PHC-formatted Argon2id hash with an embedded random 16-byte salt.
// Format: $argon2id$v=19$m=65536,t=3,p=2$<b64salt>$<b64hash>
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	if len(password) > MaxPasswordBytes {
		return "", fmt.Errorf("password exceeds maximum length of %d bytes", MaxPasswordBytes)
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	var hash []byte
	withArgonSlot(func() {
		hash = argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	})
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword validates a password against a strict PHC-formatted Argon2id hash in constant time.
func VerifyPassword(password, encoded string) bool {
	if len(password) == 0 || len(password) > MaxPasswordBytes {
		return false
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false
	}
	if parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false
	}
	var m, t uint32
	var p uint8
	var seenM, seenT, seenP bool
	for _, kv := range strings.Split(parts[3], ",") {
		pair := strings.SplitN(kv, "=", 2)
		if len(pair) != 2 {
			return false
		}
		v, err := strconv.ParseUint(pair[1], 10, 32)
		if err != nil {
			return false
		}
		switch pair[0] {
		case "m":
			if seenM {
				return false
			}
			seenM = true
			if v < argonMinMemory || v > argonMaxMemory {
				return false
			}
			m = uint32(v)
		case "t":
			if seenT {
				return false
			}
			seenT = true
			if v < argonMinTime || v > argonMaxTime {
				return false
			}
			t = uint32(v)
		case "p":
			if seenP {
				return false
			}
			seenP = true
			if v < argonMinThreads || v > argonMaxThreads {
				return false
			}
			p = uint8(v)
		default:
			return false // Reject unknown parameters.
		}
	}
	if !seenM || !seenT || !seenP {
		return false
	}
	salt, err := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil || len(salt) < argonMinSaltLen || len(salt) > argonMaxSaltLen {
		return false
	}
	want, err := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil || len(want) < argonMinHashLen || len(want) > argonMaxHashLen {
		return false
	}
	var got []byte
	withArgonSlot(func() {
		got = argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
	})
	return subtle.ConstantTimeCompare(got, want) == 1
}
