package hexa

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"runtime"
	"strings"

	"github.com/maadiii/hexa/errors"
	"golang.org/x/crypto/argon2"
)

type Password struct {
	params *Params
}

func NewPassword(p *Params) *Password {
	return &Password{p}
}

func (p *Password) Hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, saltLen)
	_, err := rand.Read(salt)
	if err != nil {
		return "", errors.Wrap(err)
	}

	key, err := derive(ctx, password, salt, p.params)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		p.params.Memory, p.params.Time, p.params.Threads,
		b64.EncodeToString(salt), b64.EncodeToString(key),
	), nil
}

func (p *Password) Verify(ctx context.Context, password, encoded string) (bool, error) {
	params, salt, key, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}

	other, err := derive(ctx, password, salt, params)
	if err != nil {
		return false, err
	}

	return subtle.ConstantTimeCompare(key, other) == 1, nil
}

type Params struct {
	Memory  uint32 // in KiB
	Time    uint32 // passes over the memory
	Threads uint8
}

// DefaultParams is RFC 9106's second recommendation: 64 MiB of memory, three
// passes and four lanes. About 50 ms here, and very expensive for anyone
// guessing passwords on GPUs.
var DefaultParams = Params{Memory: 64 * 1024, Time: 3, Threads: 4} // nolint:mnd

const (
	saltLen = 16 // bytes
	keyLen  = 32 // bytes
)

var errMalformedHash = errors.WrapCK(nil, errors.CodeBadRequest, "malformed password hash")

// hashSlots limits how many hashes run at one. Each one holds 64 MiB, so a
// burst of logins waits here, instead of running us out of memory
var hashSlots = make(chan struct{}, runtime.GOMAXPROCS(0))

// b64 is the PHC string format's base64: standard alphabet, no padding
var b64 = base64.RawStdEncoding

func derive(ctx context.Context, password string, salt []byte, params *Params) ([]byte, error) {
	select {
	case hashSlots <- struct{}{}:
		defer func() { <-hashSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	return argon2.IDKey([]byte(password), salt, params.Time, params.Memory, params.Threads, keyLen), nil
}

func decodeHash(encoded string) (p *Params, salt []byte, key []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return p, nil, nil, errMalformedHash
	}

	p = new(Params)
	if _, err = fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil {
		return p, nil, nil, errMalformedHash
	}

	salt, err = b64.DecodeString(parts[4])
	if err != nil {
		return p, nil, nil, errMalformedHash
	}

	key, err = b64.DecodeString(parts[5])
	if err != nil || len(key) == 0 {
		return p, nil, nil, errMalformedHash
	}

	return p, salt, key, nil
}
