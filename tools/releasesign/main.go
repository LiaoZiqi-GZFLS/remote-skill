// Command releasesign signs SHA256SUMS.txt with the rsk release key.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		fatal("usage: releasesign keygen|sign|verify [flags]")
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = keygen(os.Args[2:])
	case "sign":
		err = sign(os.Args[2:])
	case "verify":
		err = verify(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fatal(err.Error())
	}
}

func keygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	privatePath := fs.String("private", "", "private seed output path")
	publicPath := fs.String("public", "", "public key output path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *privatePath == "" || *publicPath == "" {
		return fmt.Errorf("usage: releasesign keygen -private FILE -public FILE")
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*privatePath), 0o700); err != nil {
		return err
	}
	if err := writeExclusive(*privatePath, []byte(base64.StdEncoding.EncodeToString(private.Seed())+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*publicPath), 0o755); err != nil {
		return err
	}
	if err := writeExclusive(*publicPath, []byte(base64.StdEncoding.EncodeToString(public)+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Println("private seed written to", *privatePath)
	fmt.Println("public key written to", *publicPath)
	return nil
}

func sign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	keyPath := fs.String("key", "", "private seed file")
	input := fs.String("file", "", "file to sign")
	output := fs.String("out", "", "signature output path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyPath == "" || *input == "" || *output == "" {
		return fmt.Errorf("usage: releasesign sign -key FILE -file FILE -out FILE")
	}
	seed, err := readBase64(*keyPath, ed25519.SeedSize)
	if err != nil {
		return fmt.Errorf("read private key: %w", err)
	}
	data, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), data)
	if err := os.WriteFile(*output, []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Println("signed", *input, "->", *output)
	return nil
}

func verify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	publicPath := fs.String("public", "", "public key file")
	input := fs.String("file", "", "signed file")
	sigPath := fs.String("sig", "", "signature file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *publicPath == "" || *input == "" || *sigPath == "" {
		return fmt.Errorf("usage: releasesign verify -public FILE -file FILE -sig FILE")
	}
	public, err := readBase64(*publicPath, ed25519.PublicKeySize)
	if err != nil {
		return err
	}
	sig, err := readBase64(*sigPath, ed25519.SignatureSize)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(public), data, sig) {
		return fmt.Errorf("signature verification failed")
	}
	fmt.Println("signature valid")
	return nil
}

func readBase64(path string, want int) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, err
	}
	if len(decoded) != want {
		return nil, fmt.Errorf("decoded key has %d bytes, want %d", len(decoded), want)
	}
	return decoded, nil
}

func writeExclusive(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func fatal(message string) {
	fmt.Fprintln(os.Stderr, "releasesign:", message)
	os.Exit(1)
}
