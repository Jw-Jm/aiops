package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func TestLicenseIssueRefusesUntrustedIssuerBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(dir, "issuer.pem")
	request := filepath.Join(dir, "request.json")
	output := filepath.Join(dir, "license.lic")
	if err = os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(request, []byte(`{"schemaVersion":"cluster-license-request/v1","product":"ops-platform","clusterUID":"11111111-1111-4111-8111-111111111111"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err = runLicense(context.Background(), []string{"issue", "--request", request, "--signing-key", key, "--output", output}, &stdout, &stderr)
	if err == nil {
		t.Fatal("untrusted issuer was accepted")
	}
	if stdout.Len() != 0 {
		t.Fatal("false success receipt")
	}
	if _, err = os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("output created for rejected issuer")
	}
}
func TestLicenseRequestReadsOnlyNativeUID(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "kubectl")
	script := "#!/bin/sh\nprintf '%s' 11111111-1111-4111-8111-111111111111\n"
	if err := os.WriteFile(tool, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	output := filepath.Join(dir, "request.json")
	var out, stderr bytes.Buffer
	if err := runLicense(t.Context(), []string{"request", "--context", "test", "--output", output}, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("11111111-1111-4111-8111-111111111111")) {
		t.Fatal("native identity missing")
	}
	if err := runLicense(t.Context(), []string{"request", "--context", "test", "--output", output}, &out, &stderr); err == nil {
		t.Fatal("request output silently overwritten")
	}
}
