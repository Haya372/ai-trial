package twofactorcrypto_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/infrastructure/twofactorcrypto"
)

func encodeKey(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func mustParse(t *testing.T, s string) twofactorcrypto.MasterKeys {
	t.Helper()
	k, err := twofactorcrypto.ParseMasterKeys(s)
	if err != nil {
		t.Fatalf("ParseMasterKeys: %v", err)
	}
	return k
}

func TestParseMasterKeys_CurrentIsLargestVersion(t *testing.T) {
	k := mustParse(t, fmt.Sprintf("3:%s,1:%s, 2:%s", encodeKey(t, 32), encodeKey(t, 32), encodeKey(t, 32)))
	if got := k.CurrentKeyVersion(); got != totp.KeyVersion(3) {
		t.Errorf("CurrentKeyVersion() = %d, want 3", got)
	}
}

func TestParseMasterKeys_Invalid(t *testing.T) {
	valid := encodeKey(t, 32)
	short := encodeKey(t, 31)
	cases := map[string]string{
		"empty":              "",
		"blank":              "   ",
		"no separator":       valid,
		"empty entry":        "1:" + valid + ",",
		"non-numeric":        "a:" + valid,
		"zero version":       "0:" + valid,
		"negative version":   "-1:" + valid,
		"too large version":  "32768:" + valid,
		"not base64url":      "1:" + strings.Repeat("!", 43),
		"padded base64":      "1:" + base64.URLEncoding.EncodeToString(make([]byte, 32)),
		"short key":          "1:" + short,
		"long key":           "1:" + encodeKey(t, 33),
		"duplicated version": "1:" + valid + ",1:" + encodeKey(t, 32),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := twofactorcrypto.ParseMasterKeys(in)
			if err == nil {
				t.Fatal("ParseMasterKeys() error = nil, want error")
			}
			// ADR-051 decision 6: the error must not echo any key material.
			for _, secret := range []string{valid, short} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error %q contains key material", err)
				}
			}
		})
	}
}

func TestMasterKeys_FormatIsRedacted(t *testing.T) {
	key := encodeKey(t, 32)
	k := mustParse(t, "1:"+key)
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%d"} {
		got := fmt.Sprintf(verb, k)
		if got != totp.Redacted {
			t.Errorf("Sprintf(%q) = %q, want %q", verb, got, totp.Redacted)
		}
	}
}
