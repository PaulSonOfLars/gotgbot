package ext

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func signedWithEmptyToken(t *testing.T) url.Values {
	t.Helper()
	query := url.Values{}
	query.Set("auth_date", "1700000000")
	query.Set("query_id", "forged")

	args := []string{"auth_date=1700000000", "query_id=forged"}
	slices.Sort(args)
	secret, err := generateHMAC256("", []byte("WebAppData"))
	if err != nil {
		t.Fatal(err)
	}
	sum, err := generateHMAC256(strings.Join(args, "\n"), secret)
	if err != nil {
		t.Fatal(err)
	}
	query.Set("hash", string(getHex(sum)))
	return query
}

func TestValidateWebAppQueryRejectsEmptyToken(t *testing.T) {
	ok, err := ValidateWebAppQuery(signedWithEmptyToken(t), "")
	if ok {
		t.Fatalf("data signed with an empty token must not validate")
	}
	if !errors.Is(err, ErrEmptyToken) {
		t.Fatalf("err = %v, want ErrEmptyToken", err)
	}
}

func TestValidateLoginQueryRejectsEmptyToken(t *testing.T) {
	ok, err := ValidateLoginQuery(url.Values{"id": {"1"}, "hash": {"00"}}, "")
	if ok {
		t.Fatalf("empty token must not validate")
	}
	if !errors.Is(err, ErrEmptyToken) {
		t.Fatalf("err = %v, want ErrEmptyToken", err)
	}
}
