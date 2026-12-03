package services

import (
	"context"
	"net/url"
	"strings"
	"testing"

	filetypes "github.com/hitkey-io/medusago/packages/core/types/src/file"
)

// mirrors s3-file-presigned-upload.spec.ts: a size is signed as the
// content-length header, none is signed without one.
func TestPresignedUploadSignsTheSize(t *testing.T) {
	s, err := NewS3FileService(map[string]any{
		"file_url":          "https://mybucket.s3.amazonaws.com",
		"region":            "us-east-1",
		"bucket":            "test-bucket",
		"access_key_id":     "test-key",
		"secret_access_key": "test-secret",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	signedHeaders := func(size *int64) string {
		res, err := s.GetPresignedUploadURL(context.Background(), filetypes.ProviderGetPresignedUploadUrlDTO{
			Filename: "image.png", MimeType: "image/png", Size: size,
		})
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(res.URL)
		if err != nil {
			t.Fatal(err)
		}
		return u.Query().Get("X-Amz-SignedHeaders")
	}
	size := int64(1234)
	if h := signedHeaders(&size); !strings.Contains(h, "content-length") {
		t.Fatalf("signed headers %q don't contain content-length", h)
	}
	if h := signedHeaders(nil); strings.Contains(h, "content-length") {
		t.Fatalf("signed headers %q contain content-length without a size", h)
	}
}
