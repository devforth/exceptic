package server

import "testing"

func TestInlineHash(t *testing.T) {
	// The SHA-256 of "body{}", as `openssl dgst -sha256 -binary | base64` gives it.
	want := "'sha256-fJgEClQWV1hGkK4qHMO0KotTsVnMYMXTq7/suurGyUo='"

	if got := InlineHash([]byte("body{}")); got != want {
		t.Fatalf("InlineHash = %s, want %s", got, want)
	}
}
