package crypto

import (
	"bytes"
	"testing"
)

func TestBoxRoundTrip(t *testing.T) {
	box, err := NewBox(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	ct, err := box.Seal([]byte("secret"), []byte("source-1"))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := box.Open(ct, []byte("source-1"))
	if err != nil || string(pt) != "secret" {
		t.Fatalf("Open = %q, %v", pt, err)
	}
	if _, err := box.Open(ct, []byte("source-2")); err == nil {
		t.Fatal("Open with different additional data succeeded")
	}
}
