package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func write(path, kind string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = pem.Encode(f, &pem.Block{Type: kind, Bytes: b})
	return errors.Join(err, f.Close())
}
func generate(priv, pub string) error {
	if priv == pub {
		return errors.New("same path")
	}
	for _, p := range []string{priv, pub} {
		if _, e := os.Lstat(p); !os.IsNotExist(e) {
			return errors.New("unsafe destination")
		}
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	a, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return err
	}
	b, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		return err
	}
	if err = write(priv, "PRIVATE KEY", a); err != nil {
		return err
	}
	return write(pub, "PUBLIC KEY", b)
}
func main() {
	priv, pub := os.Getenv("AUTH_JWT_PRIVATE_KEY_FILE"), os.Getenv("AUTH_JWT_PUBLIC_KEY_FILE")
	if priv == "" {
		priv = ".local-keys/signing.pem"
	}
	if pub == "" {
		pub = ".local-keys/verify.pem"
	}
	if generate(priv, pub) != nil {
		fmt.Fprintln(os.Stderr, "key generation failed, check permissions and use fresh destinations")
		os.Exit(1)
	}
}
