package utils

import (
	"context"
	"testing"
	"time"

	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
)

type fakeCredentials struct{ updatedAt *time.Time }

func (f fakeCredentials) GetCredentialsUpdatedAt(context.Context, string, *dal.Record) *time.Time {
	return f.updatedAt
}

func identityWith(provider string) *dal.Record {
	pi := dal.NewRecord()
	pi.Set("provider", provider)
	identity := dal.NewRecord()
	identity.Set("provider_identities", []*dal.Record{pi})
	return identity
}

func contextWithIat(iat any) *dal.Record {
	r := dal.NewRecord()
	if iat != nil {
		r.Set("iat", iat)
	}
	return r
}

func TestValidateTokenIssuedAfterCredentialsUpdate(t *testing.T) {
	updated := time.Unix(1_800_000_000, 500_000_000)
	cases := []struct {
		name     string
		svc      fakeCredentials
		ctx      *dal.Record
		identity *dal.Record
		provider string
		wantErr  bool
	}{
		{"issued before the update", fakeCredentials{&updated}, contextWithIat(float64(1_799_999_999)), identityWith("emailpass"), "emailpass", true},
		{"issued in the second of the update", fakeCredentials{&updated}, contextWithIat(float64(1_800_000_000)), identityWith("emailpass"), "emailpass", false},
		{"issued after the update", fakeCredentials{&updated}, contextWithIat(float64(1_800_000_100)), identityWith("emailpass"), "emailpass", false},
		{"no iat", fakeCredentials{&updated}, contextWithIat(nil), identityWith("emailpass"), "emailpass", true},
		{"credentials never updated", fakeCredentials{nil}, contextWithIat(float64(1)), identityWith("emailpass"), "emailpass", false},
		{"no provider in the token", fakeCredentials{&updated}, contextWithIat(float64(1)), identityWith("emailpass"), "", false},
		{"no provider identity", fakeCredentials{&updated}, contextWithIat(float64(1)), identityWith("github"), "emailpass", false},
	}
	for _, c := range cases {
		err := ValidateTokenIssuedAfterCredentialsUpdate(context.Background(), c.svc, c.ctx, c.identity, c.provider)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err = %v, want error %v", c.name, err, c.wantErr)
		}
	}
}
