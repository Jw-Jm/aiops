// Package sealrecovery fixes the private out-of-repository backup format for
// the OpenBao static auto-unseal key (ops-static-seal-recovery/v1) per the
// 2026-11-24 plan §2.2 and §4.1: the backup records the cluster UID,
// installation id, key id, the key itself and the contract version; the key id
// is derived deterministically from the key content so an id always identifies
// exactly one key, and backup files are private (0600) by contract.
package sealrecovery

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"ops-platform/internal/strictjson"
)

const (
	SchemaVersion = "ops-static-seal-recovery/v1"
	KeyPrefix     = "st-"
	keySize       = 32
)

// Fixed machine-readable codes for recovery-file handling.
const (
	CodeExists            = "SEALRECOVERY_EXISTS"
	CodePermissions       = "SEALRECOVERY_PERMISSIONS"
	CodeSchemaUnsupported = "SEALRECOVERY_SCHEMA_UNSUPPORTED"
	CodeFieldMissing      = "SEALRECOVERY_FIELD_MISSING"
	CodeFieldUnknown      = "SEALRECOVERY_FIELD_UNKNOWN"
	CodeFieldDuplicate    = "SEALRECOVERY_FIELD_DUPLICATE"
	CodeFieldInvalid      = "SEALRECOVERY_FIELD_VALUE_INVALID"
	CodeKeySize           = "SEALRECOVERY_KEY_SIZE"
	CodeKeyIDMismatch     = "SEALRECOVERY_KEY_ID_MISMATCH"
)

type Error struct {
	Code   string
	Detail string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

func errf(code, format string, a ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, a...)}
}

type RecoveryFile struct {
	SchemaVersion  string `json:"schemaVersion"`
	ClusterUID     string `json:"clusterUid"`
	InstallationID string `json:"installationId"`
	KeyID          string `json:"keyId"`
	Key            string `json:"key"`       // standard base64 of exactly 32 bytes
	CreatedAt      string `json:"createdAt"` // RFC3339 UTC
	Note           string `json:"note,omitempty"`
}

var allowedFields = map[string]struct{}{
	"schemaVersion": {}, "clusterUid": {}, "installationId": {}, "keyId": {},
	"key": {}, "createdAt": {}, "note": {},
}

// Generate returns a fresh 32-byte key from the cryptographic random source
// and its content-derived id. Every installation generates its own key; a
// clean reinstall must generate a new one, never reuse the previous key.
func Generate() ([]byte, string, error) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, "", fmt.Errorf("random source unavailable: %w", err)
	}
	id, err := KeyIDFor(key)
	if err != nil {
		return nil, "", err
	}
	return key, id, nil
}

// KeyIDFor derives the permanent identifier of one key content. The id always
// identifies exactly this content; changing the key content means a new id.
func KeyIDFor(key []byte) (string, error) {
	if len(key) != keySize {
		return "", errors.New("static seal key must be exactly 32 bytes")
	}
	sum := sha256.Sum256(key)
	return KeyPrefix + hex.EncodeToString(sum[:8]), nil
}

// SealConfigHCL renders the OpenBao seal stanza for the installer. The config
// carries only the key id and the mount path; the key itself arrives through
// the read-only Secret projection.
func SealConfigHCL(keyID, keyPath string) (string, error) {
	if keyID == "" || keyPath == "" {
		return "", errors.New("key id and key path are required")
	}
	if !path.IsAbs(keyPath) {
		return "", errors.New("key path must be absolute inside the OpenBao container")
	}
	return fmt.Sprintf("seal \"static\" {\n  current_key_id = %q\n  current_key    = \"file://%s\"\n}\n", keyID, keyPath), nil
}

// WriteBackup writes the private backup file, refusing to overwrite an
// existing backup (a second install must never silently replace another
// installation's recovery material). The file is 0600 by explicit chmod so a
// permissive umask cannot leak it.
func WriteBackup(path string, f RecoveryFile) (err error) {
	if err := validate(&f); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return errf(CodeExists, "refusing to overwrite existing backup %s", path)
	}
	if err != nil {
		return err
	}
	defer func() {
		_ = file.Close()
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if err = file.Chmod(0o600); err != nil {
		return err
	}
	if _, err = file.Write(b); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	return file.Close()
}

// LoadBackup reads and fully re-validates a backup file, including the
// 0600 permission contract and the key-id/content binding.
func LoadBackup(path string) (RecoveryFile, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return RecoveryFile{}, err
	}
	if fi.Mode().Perm() != 0o600 {
		return RecoveryFile{}, errf(CodePermissions, "backup %s must have 0600 permissions, got %o", path, fi.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return RecoveryFile{}, err
	}
	if serr := strictjson.Scan(raw); serr != nil {
		return RecoveryFile{}, mapScan(serr)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return RecoveryFile{}, errf(CodeFieldInvalid, "not a JSON object: %v", err)
	}
	for name := range fields {
		if _, ok := allowedFields[name]; !ok {
			return RecoveryFile{}, errf(CodeFieldUnknown, "unknown field %q", name)
		}
	}
	for name := range allowedFields {
		if _, ok := fields[name]; !ok && name != "note" {
			return RecoveryFile{}, errf(CodeFieldMissing, "missing field %q", name)
		}
	}
	var f RecoveryFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return RecoveryFile{}, errf(CodeFieldInvalid, "not a valid recovery document: %v", err)
	}
	if err := validate(&f); err != nil {
		return RecoveryFile{}, err
	}
	return f, nil
}

func validate(f *RecoveryFile) error {
	if f.SchemaVersion != SchemaVersion {
		return errf(CodeSchemaUnsupported, "schemaVersion must be %q, got %q", SchemaVersion, f.SchemaVersion)
	}
	if _, err := uuid.Parse(f.ClusterUID); err != nil {
		return errf(CodeFieldInvalid, "clusterUid must be a UUID, got %q", f.ClusterUID)
	}
	if f.InstallationID == "" {
		return errf(CodeFieldMissing, "installationId is required")
	}
	if !strings.HasSuffix(f.CreatedAt, "Z") {
		return errf(CodeFieldInvalid, "createdAt must be UTC with Z suffix, got %q", f.CreatedAt)
	}
	if _, err := time.Parse(time.RFC3339, f.CreatedAt); err != nil {
		return errf(CodeFieldInvalid, "createdAt is not RFC3339: %v", err)
	}
	key, err := base64.StdEncoding.DecodeString(f.Key)
	if err != nil {
		return errf(CodeFieldInvalid, "key is not valid base64: %v", err)
	}
	if len(key) != keySize {
		return errf(CodeKeySize, "key must decode to exactly %d bytes, got %d", keySize, len(key))
	}
	id, err := KeyIDFor(key)
	if err != nil {
		return err
	}
	if f.KeyID != id {
		return errf(CodeKeyIDMismatch, "keyId %q does not identify this key content (expected %q)", f.KeyID, id)
	}
	return nil
}

func mapScan(s *strictjson.Error) error {
	switch s.Kind {
	case strictjson.KindDuplicate:
		return errf(CodeFieldDuplicate, "%s", s.Error())
	case strictjson.KindNotObject, strictjson.KindMalformed, strictjson.KindTrailing:
		return errf(CodeFieldInvalid, "%s", s.Error())
	}
	return errf(CodeFieldInvalid, "%s", s.Error())
}
