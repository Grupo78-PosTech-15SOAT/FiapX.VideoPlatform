// Package security implementa o hash de senhas com bcrypt.
package security

import "golang.org/x/crypto/bcrypt"

// BcryptHasher gera hashes bcrypt com o custo configurado.
type BcryptHasher struct{ Cost int }

// Hash gera o hash da senha.
func (b BcryptHasher) Hash(plain string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(plain), b.Cost)
	return string(h), err
}

// Compare retorna nil quando a senha confere com o hash.
func (b BcryptHasher) Compare(hash, plain string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain))
}
