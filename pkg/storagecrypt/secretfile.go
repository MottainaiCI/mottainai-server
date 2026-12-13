/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package storagecrypt

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
)

// DecryptSecretFile decrypts a file encrypted with the lxd-compose
// format: base64 of salt | nonce | ciphertext (Argon2id + AES-256-GCM),
// the output of
//
//	lxd-compose security encrypt --secrets-file <plain file> --to <file>
//
// key is the base64 key (lxd-compose security genkey). The trailing
// newlines of the decrypted content are removed. The caller should wipe
// the returned buffer when it isn't needed anymore.
func DecryptSecretFile(path, b64key string, opts DKAOptions) ([]byte, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	key, err := ParseKey(b64key)
	if err != nil {
		return nil, err
	}
	defer wipe(key)

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	defer wipe(data)

	enc, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(data)))
	if err != nil {
		return nil, fmt.Errorf("%s: invalid content (base64 expected): %w", path, err)
	}
	defer wipe(enc)

	k, err := NewKey(key, opts)
	if err != nil {
		return nil, err
	}
	defer k.Wipe()

	plain, err := k.DecryptBytes(enc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, ErrAuth)
	}
	plain = bytes.TrimRight(plain, "\r\n")
	if len(plain) == 0 {
		wipe(plain)
		return nil, errors.New(path + ": empty secret")
	}
	return plain, nil
}
