package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKeygenSignVerify(t *testing.T) {
	dir := t.TempDir()
	private := filepath.Join(dir, "release.key")
	public := filepath.Join(dir, "release.pub")
	input := filepath.Join(dir, "SHA256SUMS.txt")
	signature := filepath.Join(dir, "SHA256SUMS.txt.sig")
	if err := os.WriteFile(input, []byte("abc  rsk_test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := keygen([]string{"-private", private, "-public", public}); err != nil {
		t.Fatal(err)
	}
	if err := keygen([]string{"-private", private, "-public", public}); err == nil {
		t.Fatal("keygen must not overwrite an existing private key")
	}
	if err := sign([]string{"-key", private, "-file", input, "-out", signature}); err != nil {
		t.Fatal(err)
	}
	if err := verify([]string{"-public", public, "-file", input, "-sig", signature}); err != nil {
		t.Fatal(err)
	}
}
