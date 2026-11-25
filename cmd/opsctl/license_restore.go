package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"ops-platform/internal/bundle"
)

type licenseObject struct {
	Metadata struct {
		UID             string            `json:"uid"`
		ResourceVersion string            `json:"resourceVersion"`
		Labels          map[string]string `json:"labels"`
	} `json:"metadata"`
}

func restoreLicense(ctx context.Context, run bundle.CommandRunner, kubeContext, namespace, namespaceUID, installation, previousUID, token string) (string, error) {
	k := []string{"--context", kubeContext, "-n", namespace}
	get := func(kind, name string) (licenseObject, error) {
		raw, err := run(ctx, "kubectl", append(append([]string{}, k...), "get", kind, name, "--ignore-not-found=true", "-o", "json")...)
		var obj licenseObject
		if err != nil {
			return obj, errors.New("license recovery target unreadable")
		}
		if len(bytes.TrimSpace(raw)) != 0 && json.Unmarshal(raw, &obj) != nil {
			return obj, errors.New("license recovery target invalid")
		}
		return obj, nil
	}
	ns, err := get("namespace", namespace)
	if err != nil {
		return "", err
	}
	if ns.Metadata.UID != namespaceUID || ns.Metadata.Labels["ops.platform.io/managed-by"] != "opsctl-bootstrap" || ns.Metadata.Labels["ops.platform.io/installation-id"] != installation {
		return "", errors.New("license recovery installation identity mismatch")
	}
	cm, err := get("configmap", "ops-platform-license")
	if err != nil {
		return "", err
	}
	labels := map[string]string{"ops.platform.io/managed-by": "opsctl-bootstrap", "ops.platform.io/installation-id": installation}
	document := map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": "ops-platform-license", "namespace": namespace, "labels": labels}, "data": map[string]string{"license": token}}
	verb := "create"
	if cm.Metadata.UID != "" {
		if previousUID == "" || previousUID != cm.Metadata.UID || cm.Metadata.ResourceVersion == "" || cm.Metadata.Labels["ops.platform.io/managed-by"] != labels["ops.platform.io/managed-by"] || cm.Metadata.Labels["ops.platform.io/installation-id"] != installation {
			return "", errors.New("license recovery object identity mismatch")
		}
		verb = "replace"
		metadata := document["metadata"].(map[string]any)
		metadata["uid"] = cm.Metadata.UID
		metadata["resourceVersion"] = cm.Metadata.ResourceVersion
	} else if previousUID != "" {
		return "", errors.New("license recovery object disappeared")
	}
	// Recheck the namespace immediately before the object write; replace also uses UID/RV.
	current, err := get("namespace", namespace)
	if err != nil || current.Metadata.UID != ns.Metadata.UID || current.Metadata.Labels["ops.platform.io/installation-id"] != installation {
		return "", errors.New("license recovery namespace changed")
	}
	raw, err := json.Marshal(document)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "ops-license-restore-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "license.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		return "", err
	}
	result, err := run(ctx, "kubectl", append(k, verb, "-f", path, "-o", "jsonpath={.metadata.uid}")...)
	if err != nil {
		return "", errors.New("license recovery write rejected")
	}
	return string(result), nil
}

func runLicenseRestore(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	f := flag.NewFlagSet("opsctl license restore", flag.ContinueOnError)
	f.SetOutput(stderr)
	kubeContext := f.String("context", "", "explicit deployment context")
	namespace := f.String("namespace", "", "owned installation namespace")
	namespaceUID := f.String("namespace-uid", "", "expected namespace UID")
	installation := f.String("installation-id", "", "expected installation identity")
	previousUID := f.String("previous-license-uid", "", "required existing license ConfigMap UID")
	file := f.String("file", "", "external original license")
	auditPath := f.String("audit-config", "", "private external database/tenant audit input; omit only for offline recovery")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *kubeContext == "" || *namespace == "" || *namespaceUID == "" || *installation == "" || *file == "" {
		return errors.New("restore requires context, namespace, namespace-uid, installation-id and file")
	}
	var auditInput *licenseRestoreAuditInput
	if *auditPath != "" {
		input, err := readLicenseRestoreAuditInput(*auditPath)
		if err != nil {
			return err
		}
		if err = validateLicenseAuditTarget(ctx, *kubeContext, *namespace, input.TenantID); err != nil {
			return err
		}
		auditInput = &input
	}
	token, err := readLicenseToken(*file)
	if err != nil {
		return err
	}
	p, err := verifyLicenseToken(ctx, *kubeContext, token)
	if err != nil {
		return err
	}
	uid, err := restoreLicense(ctx, func(ctx context.Context, command string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, command, args...).Output()
	}, *kubeContext, *namespace, *namespaceUID, *installation, *previousUID, token)
	if err != nil {
		return err
	}
	receipt := map[string]any{"operation": "license.restore", "clusterUID": p.ClusterUID, "licenseId": p.LicenseID, "namespaceUID": *namespaceUID, "installationId": *installation, "objectUID": uid, "businessAudit": "PENDING_RECONCILIATION", "businessAuditReason": "PRIVATE_AUDIT_INPUT_NOT_PROVIDED", "businessDataReset": false}
	if auditInput != nil {
		id, err := appendLicenseRestoreAudit(ctx, *kubeContext, *auditInput, receipt)
		if err != nil {
			receipt["businessAuditReason"] = "BUSINESS_AUDIT_UNAVAILABLE"
		} else {
			receipt["businessAudit"] = "RECORDED"
			receipt["auditRecordId"] = id
			delete(receipt, "businessAuditReason")
		}
	}
	return json.NewEncoder(stdout).Encode(receipt)
}
