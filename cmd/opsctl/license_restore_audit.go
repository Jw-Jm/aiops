package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/audit"
	"ops-platform/internal/persistence"
	"ops-platform/internal/strictjson"
)

type licenseRestoreAuditInput struct {
	SchemaVersion string    `json:"schemaVersion"`
	DatabaseURL   string    `json:"databaseUrl"`
	TenantID      uuid.UUID `json:"tenantId"`
}

func readLicenseRestoreAuditInput(path string) (licenseRestoreAuditInput, error) {
	var input licenseRestoreAuditInput
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || !outsideGitTree(path) {
		return input, errors.New("audit input must be a private regular file outside Git")
	}
	raw, err := readBoundedFile(path, 256<<10)
	if err != nil || strictjson.Scan(raw) != nil {
		return input, errors.New("audit input invalid")
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || input.SchemaVersion != "license-audit-input/v1" || input.DatabaseURL == "" || input.TenantID == uuid.Nil {
		return input, errors.New("audit input invalid")
	}
	return input, nil
}

func validateLicenseAuditTarget(ctx context.Context, kubeContext, namespace string, tenant uuid.UUID) error {
	raw, err := exec.CommandContext(ctx, "kubectl", "--context", kubeContext, "-n", namespace, "get", "deployment", "ops-api", "-o", "json").Output()
	if err != nil {
		return errors.New("audit target deployment unavailable; omit audit input only for offline recovery")
	}
	var deployment struct {
		Metadata struct {
			UID         string            `json:"uid"`
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
		Spec struct {
			Template struct {
				Spec struct {
					Containers []struct {
						Name string `json:"name"`
						Env  []struct {
							Name  string `json:"name"`
							Value string `json:"value"`
						} `json:"env"`
					} `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
	}
	if json.Unmarshal(raw, &deployment) != nil || deployment.Metadata.UID == "" || deployment.Metadata.Annotations["meta.helm.sh/release-namespace"] != namespace {
		return errors.New("audit target identity mismatch")
	}
	for _, c := range deployment.Spec.Template.Spec.Containers {
		if c.Name == "api" {
			for _, env := range c.Env {
				if env.Name == "NATIVE_AUTH_TENANT_ID" && env.Value == tenant.String() {
					return nil
				}
			}
		}
	}
	return errors.New("audit tenant must match the installed native API tenant")
}

func appendLicenseRestoreAudit(ctx context.Context, kubeContext string, input licenseRestoreAuditInput, receipt map[string]any) (string, error) {
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(bounded, "kubectl", "--context", kubeContext, "auth", "whoami", "-o", "json").Output()
	var actor struct {
		Status struct {
			UserInfo struct {
				Username string `json:"username"`
			} `json:"userInfo"`
		} `json:"status"`
	}
	if err != nil || json.Unmarshal(raw, &actor) != nil || actor.Status.UserInfo.Username == "" {
		return "", errors.New("native Kubernetes operator identity unavailable")
	}
	pool, err := pgxpool.New(bounded, input.DatabaseURL)
	if err != nil {
		return "", errors.New("audit database unavailable")
	}
	defer pool.Close()
	id, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	entry, err := licenseRestoreAuditEntry(input.TenantID, id, actor.Status.UserInfo.Username, receipt)
	if err != nil {
		return "", err
	}
	err = persistence.WithTenantTx(bounded, pool, input.TenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(bounded, "SET LOCAL ROLE api_runtime_role"); err != nil {
			return err
		}
		_, err := audit.Append(bounded, tx, entry)
		return err
	})
	if err != nil {
		return "", errors.New("audit append unavailable")
	}
	return id.String(), nil
}

func licenseRestoreAuditEntry(tenant, recordID uuid.UUID, actor string, receipt map[string]any) (audit.Entry, error) {
	cluster, ok := receipt["clusterUID"].(string)
	entityID, err := uuid.Parse(cluster)
	if !ok || err != nil || entityID == uuid.Nil {
		return audit.Entry{}, errors.New("audit cluster identity invalid")
	}
	payload := map[string]any{}
	for _, key := range []string{"operation", "clusterUID", "licenseId", "namespaceUID", "installationId", "objectUID", "businessDataReset"} {
		payload[key] = receipt[key]
	}
	// The license ID is contract-defined text; the licensed cluster supplies
	// the stable UUID required by the audit entity column.
	return audit.Entry{TenantID: tenant, RecordID: recordID, EventType: "product.license_restored", EntityKind: "cluster_license", EntityID: entityID, Subject: "kubernetes-operator:" + actor, Payload: payload}, nil
}
