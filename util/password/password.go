package password

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"fmt"

	"github.com/maadiii/hexa/errors"
	"golang.org/x/crypto/argon2"
)

type Password struct {
	params *Params
}

func New(p *Params) *Password {
	return &Password{p}
}

func (p Password) Hash(ctx context.Context, password string) (string, error) {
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
