package sealrecovery

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func validFile(t *testing.T) RecoveryFile {
	t.Helper()
	key, id, err := Generate()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return RecoveryFile{
		SchemaVersion:  SchemaVersion,
		ClusterUID:     uuid.NewString(),
		InstallationID: "inst-20261124-1",
		KeyID:          id,
		Key:            base64.StdEncoding.EncodeToString(key),
		CreatedAt:      "2026-11-24T00:00:00Z",
		Note:           "prototype backup",
	}
}

func TestGenerateAndKeyIDBinding(t *testing.T) {
	key, id, err := Generate()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(key) != keySize {
		t.Fatalf("key size %d", len(key))
	}
	if !strings.HasPrefix(id, KeyPrefix) {
		t.Fatalf("id %q lacks prefix", id)
	}
	again, err := KeyIDFor(key)
	if err != nil || again != id {
		t.Fatalf("id not deterministic: %q vs %q (%v)", again, id, err)
	}
	other := append([]byte(nil), key...)
	other[0] ^= 0x01
	otherID, err := KeyIDFor(other)
	if err != nil || otherID == id {
		t.Fatalf("different content must yield a different id: %q vs %q", otherID, id)
	}
	if _, err := KeyIDFor(key[:16]); err == nil {
		t.Fatal("short key accepted")
	}
}

func TestWriteLoadRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "backup.json")
	f := validFile(t)
	if err := WriteBackup(path, f); err != nil {
		t.Fatalf("write: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("backup permissions %o, want 0600", fi.Mode().Perm())
	}
	got, err := LoadBackup(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.KeyID != f.KeyID || got.Key != f.Key || got.InstallationID != f.InstallationID {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}
	err = WriteBackup(path, f)
	var cerr *Error
	if !errors.As(err, &cerr) || cerr.Code != CodeExists {
		t.Fatalf("overwrite: want %s, got %v", CodeExists, err)
	}
}

func TestWriteBackupConcurrentCreatorsPreserveWinner(t *testing.T) {
	const writers = 16
	for round := 0; round < 8; round++ {
		backupPath := filepath.Join(t.TempDir(), "backup.json")
		type result struct {
			file RecoveryFile
			err  error
		}
		start := make(chan struct{})
		results := make(chan result, writers)
		var ready sync.WaitGroup
		ready.Add(writers)
		for i := 0; i < writers; i++ {
			file := validFile(t)
			go func() {
				ready.Done()
				<-start
				results <- result{file: file, err: WriteBackup(backupPath, file)}
			}()
		}
		ready.Wait()
		close(start)
		var winner RecoveryFile
		successes := 0
		for i := 0; i < writers; i++ {
			r := <-results
			if r.err == nil {
				successes++
				winner = r.file
			} else {
				var refusal *Error
				if !errors.As(r.err, &refusal) || refusal.Code != CodeExists {
					t.Fatalf("concurrent writer: %v", r.err)
				}
			}
		}
		if successes != 1 {
			t.Fatalf("got %d successful writers, want exactly one", successes)
		}
		stored, err := LoadBackup(backupPath)
		if err != nil || stored != winner {
			t.Fatalf("backup differs from the successful writer: %v", err)
		}
	}
}

func TestLoadPermissionsRefusal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "backup.json")
	if err := WriteBackup(path, validFile(t)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	_, err := LoadBackup(path)
	var cerr *Error
	if !errors.As(err, &cerr) || cerr.Code != CodePermissions {
		t.Fatalf("want %s, got %v", CodePermissions, err)
	}
}

func TestFieldRejections(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		mut  func(f *RecoveryFile)
		code string
	}{
		{"wrong schema", func(f *RecoveryFile) { f.SchemaVersion = "ops-static-seal-recovery/v2" }, CodeSchemaUnsupported},
		{"bad cluster uid", func(f *RecoveryFile) { f.ClusterUID = "nope" }, CodeFieldInvalid},
		{"empty installation", func(f *RecoveryFile) { f.InstallationID = "" }, CodeFieldMissing},
		{"local created at", func(f *RecoveryFile) { f.CreatedAt = "2026-11-24T08:00:00+08:00" }, CodeFieldInvalid},
		{"short key", func(f *RecoveryFile) { f.Key = base64.StdEncoding.EncodeToString(make([]byte, 16)) }, CodeKeySize},
		{"key id mismatch", func(f *RecoveryFile) { f.KeyID = KeyPrefix + "0000000000000000" }, CodeKeyIDMismatch},
	}
	for i, c := range cases {
		f := validFile(t)
		c.mut(&f)
		path := filepath.Join(dir, c.name+".json")
		// Write the tampered document directly: WriteBackup validates and
		// would refuse these inputs, and this test targets LoadBackup.
		b, _ := json.MarshalIndent(f, "", "  ")
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatalf("%s: write: %v", c.name, err)
		}
		_, err := LoadBackup(path)
		var cerr *Error
		if !errors.As(err, &cerr) || cerr.Code != c.code {
			t.Fatalf("%s: want %s, got %v", c.name, c.code, err)
		}
		_ = i
	}
}

func TestStrictLoadRejections(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		return path
	}
	base := `{"schemaVersion":"` + SchemaVersion + `","clusterUid":"` + uuid.NewString() + `","installationId":"i","keyId":"x","key":"` + base64.StdEncoding.EncodeToString(make([]byte, 32)) + `","createdAt":"2026-11-24T00:00:00Z"`
	cases := []struct {
		name    string
		content string
		code    string
	}{
		{"unknown field", base + `,"tier":"gold"}`, CodeFieldUnknown},
		{"duplicate key", strings.Replace(base+`,"note":"n"`, `"installationId":"i"`, `"installationId":"i","installationId":"j"`, 1) + `}`, CodeFieldDuplicate},
		{"trailing data", base + `} extra`, CodeFieldInvalid},
		{"not an object", `[1]`, CodeFieldInvalid},
	}
	for _, c := range cases {
		_, err := LoadBackup(write(c.name+".json", c.content))
		var cerr *Error
		if !errors.As(err, &cerr) || cerr.Code != c.code {
			t.Fatalf("%s: want %s, got %v", c.name, c.code, err)
		}
	}
}

func TestSealConfigHCL(t *testing.T) {
	hcl, err := SealConfigHCL("st-0011223344556677", "/openbao/secrets/unseal.key")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{`current_key_id = "st-0011223344556677"`, `file:///openbao/secrets/unseal.key`, `seal "static"`} {
		if !strings.Contains(hcl, want) {
			t.Fatalf("fragment missing %q:\n%s", want, hcl)
		}
	}
	if _, err := SealConfigHCL("id", "relative/key"); err == nil {
		t.Fatal("relative path accepted")
	}
	if _, err := SealConfigHCL("", "/abs"); err == nil {
		t.Fatal("empty key id accepted")
	}
}
