package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"ops-platform/internal/bundle"
	"ops-platform/internal/profile"
	"ops-platform/internal/sealrecovery"
)

// Retry reuses the attributed key and backup; missing credentials never cause
// replacement of an initialized store's seal key.
func provisionAutoUnseal(ctx context.Context, p profile.ResolvedProfile, namespace string, run bundle.CommandRunner, backupPath string, stderr io.Writer) error {
	k := []string{"--context", p.Kubernetes.Context, "-n", namespace}
	command := func(args ...string) ([]byte, error) {
		return run(ctx, "kubectl", append(append([]string{}, k...), args...)...)
	}
	raw, err := command("get", "namespace", namespace, "-o", "json")
	if err != nil {
		return errors.New("AUTO_UNSEAL_INSTALLATION_UNAVAILABLE")
	}
	var ns struct {
		Metadata struct {
			UID    string            `json:"uid"`
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
	}
	if json.Unmarshal(raw, &ns) != nil || ns.Metadata.UID == "" || ns.Metadata.Labels["ops.platform.io/managed-by"] != "opsctl-bootstrap" {
		return errors.New("AUTO_UNSEAL_INSTALLATION_INVALID")
	}
	installation := ns.Metadata.Labels["ops.platform.io/installation-id"]
	if id, e := uuid.Parse(installation); e != nil || id == uuid.Nil {
		return errors.New("AUTO_UNSEAL_INSTALLATION_INVALID")
	}
	raw, err = command("get", "secret", "ops-openbao-auto-unseal", "--ignore-not-found=true", "-o", "json")
	if err != nil {
		return errors.New("AUTO_UNSEAL_SECRET_UNREADABLE")
	}
	exists := len(raw) > 0
	backup, backupErr := sealrecovery.LoadBackup(backupPath)
	if backupErr != nil {
		if _, e := os.Lstat(backupPath); !os.IsNotExist(e) {
			return backupErr
		}
	}
	var key []byte
	var keyID string
	if exists {
		var secret struct {
			Metadata struct {
				Labels map[string]string `json:"labels"`
			} `json:"metadata"`
			Data map[string]string `json:"data"`
		}
		if json.Unmarshal(raw, &secret) != nil || secret.Metadata.Labels["ops.platform.io/installation-id"] != installation {
			return errors.New("AUTO_UNSEAL_SECRET_FOREIGN")
		}
		key, err = base64.StdEncoding.DecodeString(secret.Data["unseal.key"])
		if err != nil {
			return errors.New("AUTO_UNSEAL_SECRET_INVALID")
		}
		id, e := base64.StdEncoding.DecodeString(secret.Data["keyId"])
		if e != nil {
			return errors.New("AUTO_UNSEAL_SECRET_INVALID")
		}
		keyID = string(id)
		computed, e := sealrecovery.KeyIDFor(key)
		if e != nil || computed != keyID {
			return errors.New("AUTO_UNSEAL_SECRET_INVALID")
		}
	} else if backupErr == nil {
		key, err = base64.StdEncoding.DecodeString(backup.Key)
		if err != nil {
			return errors.New("AUTO_UNSEAL_BACKUP_INVALID")
		}
		keyID = backup.KeyID
	} else {
		claims, e := command("get", "pvc", "-o", "json")
		var list struct {
			Items *[]json.RawMessage `json:"items"`
		}
		if e != nil || json.Unmarshal(claims, &list) != nil || list.Items == nil || len(*list.Items) != 0 {
			return errors.New("AUTO_UNSEAL_MISSING_KEY_WITH_EXISTING_STORAGE: restore matching backup; never regenerate")
		}
		key, keyID, err = sealrecovery.Generate()
		if err != nil {
			return err
		}
	}
	if backupErr == nil {
		if backup.InstallationID != installation || backup.ClusterUID != p.Kubernetes.ClusterUID || backup.KeyID != keyID || backup.Key != base64.StdEncoding.EncodeToString(key) {
			return errors.New("AUTO_UNSEAL_BACKUP_BINDING_MISMATCH")
		}
	} else {
		backup = sealrecovery.RecoveryFile{SchemaVersion: sealrecovery.SchemaVersion, ClusterUID: p.Kubernetes.ClusterUID, InstallationID: installation, KeyID: keyID, Key: base64.StdEncoding.EncodeToString(key), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
		if err = sealrecovery.WriteBackup(backupPath, backup); err != nil {
			return err
		}
	}
	if !exists {
		document := map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "ops-openbao-auto-unseal", "namespace": namespace, "labels": map[string]string{"ops.platform.io/installation-id": installation, "ops.platform.io/managed-by": "opsctl-bootstrap"}}, "type": "Opaque", "data": map[string]string{"unseal.key": base64.StdEncoding.EncodeToString(key), "keyId": base64.StdEncoding.EncodeToString([]byte(keyID))}}
		dir, e := os.MkdirTemp("", "ops-auto-seal-")
		if e != nil {
			return e
		}
		defer os.RemoveAll(dir)
		file := filepath.Join(dir, "secret.json")
		encoded, _ := json.Marshal(document)
		if e = os.WriteFile(file, encoded, 0600); e != nil {
			return e
		}
		if _, e = command("create", "-f", file); e != nil {
			return errors.New("AUTO_UNSEAL_SECRET_CREATE_FAILED: private backup preserved for retry")
		}
	}
	fmt.Fprintln(stderr, "Static auto-unseal key and private backup verified for this installation.")
	return nil
}
