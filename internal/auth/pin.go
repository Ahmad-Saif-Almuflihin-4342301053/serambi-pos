package auth

import "errors"

var ErrInvalidPIN = errors.New("PIN kasir wajib tepat 6 digit angka")

// IsValidSixDigitPIN returns true if pin is exactly 6 ASCII digits.
func IsValidSixDigitPIN(pin string) bool {
	if len(pin) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		if pin[i] < '0' || pin[i] > '9' {
			return false
		}
	}
	return true
}

// HashPIN hashes a 6-digit staff PIN with Argon2id.
func HashPIN(pin string) (string, error) {
	if !IsValidSixDigitPIN(pin) {
		return "", ErrInvalidPIN
	}
	return hashSecretArgon2id(pin)
}

// VerifyPIN verifies a 6-digit staff PIN against the stored Argon2id hash.
func VerifyPIN(pin, encodedHash string) (bool, error) {
	if !IsValidSixDigitPIN(pin) || encodedHash == "" {
		return false, nil
	}
	return VerifyPassword(pin, encodedHash)
}
