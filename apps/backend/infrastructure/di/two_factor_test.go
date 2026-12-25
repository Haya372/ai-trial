package di

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/infrastructure/twofactorcrypto"
)

func TestNewContainer_rejectsMissingOrInvalidTwoFactorMasterKeys(t *testing.T) {
	t.Setenv("WEB_APP_ORIGIN", "http://localhost:5173")
	const shortKey = "c2hvcnQta2V5"
	cases := map[string]struct {
		raw  string
		want error
	}{
		"missing":   {"", twofactorcrypto.ErrMasterKeysEmpty},
		"short key": {"1:" + shortKey, twofactorcrypto.ErrMasterKeyLength},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TWO_FACTOR_MASTER_KEYS", tc.raw)
			_, err := NewContainer(context.Background())
			if !errors.Is(err, tc.want) {
				t.Fatalf("NewContainer error = %v, want %v", err, tc.want)
			}
			if strings.Contains(err.Error(), shortKey) {
				t.Errorf("NewContainer error %q contains key material", err)
			}
		})
	}
}

func TestNewContainer_providesTwoFactorCrypto(t *testing.T) {
	t.Setenv("WEB_APP_ORIGIN", "http://localhost:5173")
	c, err := NewContainer(context.Background())
	if err != nil {
		t.Fatalf("NewContainer error = %v", err)
	}
	err = c.Invoke(func(cipher totp.SecretCipher, hasher twofactorcredential.RecoveryCodeHasher) {
		userID := uuid.New()
		secret, err := totp.GenerateSecret()
		if err != nil {
			t.Fatalf("GenerateSecret: %v", err)
		}
		enc, version, err := cipher.Encrypt(userID, secret)
		if err != nil {
			t.Fatalf("Encrypt: %v", err)
		}
		got, err := cipher.Decrypt(userID, enc, version)
		if err != nil {
			t.Fatalf("Decrypt: %v", err)
		}
		if !bytes.Equal(got.Bytes(), secret.Bytes()) {
			t.Error("decrypted secret differs")
		}
		if _, err := hasher.Hash(userID, "abcde12345", hasher.CurrentKeyVersion()); err != nil {
			t.Errorf("Hash: %v", err)
		}
	})
	if err != nil {
		t.Fatalf("Invoke(two-factor crypto) error = %v", err)
	}
}

func TestProviders_ResolveTwoFactorCredentialRepository(t *testing.T) {
	c := newDryRunContainer(t)
	if err := c.Invoke(func(twofactorcredential.Repository) {}); err != nil {
		t.Fatalf("resolve two-factor credential repository: %v", err)
	}
}

func TestProviders_ResolveTotpRegistrationRepository(t *testing.T) {
	c := newDryRunContainer(t)
	if err := c.Invoke(func(totpregistration.Repository) {}); err != nil {
		t.Fatalf("resolve totp registration repository: %v", err)
	}
}

func TestProviders_ResolveTwoFactorChallengeRepository(t *testing.T) {
	c := newDryRunContainer(t)
	if err := c.Invoke(func(twofactorchallenge.Repository) {}); err != nil {
		t.Fatalf("resolve two-factor challenge repository: %v", err)
	}
}
