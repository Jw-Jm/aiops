package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSealRestoreRequiresExistingBackupBeforeAnyClusterCommand(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "called")
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte("#!/bin/sh\n: > '"+marker+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	backup := filepath.Join(dir, "missing.json")
	var out, stderr bytes.Buffer
	err := runRestoreSeal(t.Context(), []string{"--profile", "not-read", "--backup-file", backup, "--namespace-uid", "ns", "--installation-id", "install"}, &out, &stderr)
	if err == nil || !strings.Contains(err.Error(), "no such file") || out.Len() != 0 {
		t.Fatalf("err=%v output=%q", err, out.String())
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatal("restore generated replacement material")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("cluster command ran without backup")
	}
}
