package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/datascope"
	"ops-platform/internal/evidence"
	"ops-platform/internal/persistence"
)

var errSP04RegistrationPending = errors.New("source registration requires matching runtime material")

// Only existing, deployment-pinned source identities/endpoints are reconciled.
// Credential changes and scope expansion require matching runtime provisioning.
func reconcileSP04Registrations(ctx context.Context, pool persistence.TxBeginner, c *SP04Config) error {
	if len(c.Clusters) == 0 && len(c.Sources) == 0 {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	clusters := []SP04Cluster{}
	for _, cluster := range c.Clusters {
		expected := evidence.Binding{Tenant: cluster.Tenant, SourceID: cluster.SourceID, Revision: cluster.SourceRevision, SourceType: "kubernetes", BackendLogicalID: cluster.BackendLogicalID, ScopeMapping: datascope.Mapping{Scopes: map[string][]string{"cluster": {cluster.ClusterUID}, "namespace": cluster.Namespaces}}}
		current, enabled, err := currentSP04Binding(bounded, pool, expected, cluster.ClusterUID, cluster.AuthRef, cluster.CredentialRevision)
		if err != nil {
			return err
		}
		if !enabled {
			continue
		}
		if current.Revision == cluster.SourceRevision {
			if err := validateCollectorScope(cluster, current); err != nil {
				return err
			}
		}
		cluster.SourceRevision = current.Revision
		cluster.Namespaces = append([]string(nil), current.ScopeMapping.Scopes["namespace"]...)
		if err := validateCollectorScope(cluster, current); err != nil {
			return err
		}
		clusters = append(clusters, cluster)
	}
	sources := []SP04Source{}
	for _, source := range c.Sources {
		if source.Binding.SourceType != "" && source.Binding.SourceType != source.Name {
			return errSP04RegistrationPending
		}
		expected := source.Binding
		expected.SourceType = source.Name
		current, enabled, err := currentSP04Binding(bounded, pool, expected, "", source.AuthRef, source.CredentialRevision)
		if err != nil {
			return err
		}
		if !enabled {
			continue
		}
		if source.AuthRef != "" && source.CredentialFile != "" {
			if err := verifySourceCredentialMaterial(bounded, pool, expected.Tenant, expected.SourceID, source.CredentialFile, source.AuthRef, source.CredentialRevision, current.Revision); err != nil {
				return err
			}
		}
		source.Binding = current
		sources = append(sources, source)
	}
	c.Clusters, c.Sources = clusters, sources
	return nil
}

func currentSP04Binding(ctx context.Context, pool persistence.TxBeginner, expected evidence.Binding, cluster, materialAuthRef string, materialRevision int64) (current evidence.Binding, enabled bool, err error) {
	tenant, err := uuid.Parse(expected.Tenant)
	if err != nil {
		return current, false, errSP04RegistrationPending
	}
	if id, e := uuid.Parse(expected.SourceID); e != nil || id == uuid.Nil || expected.Revision < 1 {
		return current, false, errSP04RegistrationPending
	}
	current = expected
	err = persistence.WithTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		var status, authRef, typ, backend, clusterUID string
		var credential int64
		var active bool
		var mapping []byte
		err := tx.QueryRow(ctx, `SELECT s.status,s.auth_ref,s.credential_revision,s.revision,s.source_type,s.backend_logical_id,s.data_scope_mapping,COALESCE(c.cluster_uid,''),t.status='active' AND (c.cluster_id IS NULL OR c.status='active') FROM platform.source_registrations s JOIN platform.tenants t USING(tenant_id) LEFT JOIN platform.cluster_registrations c USING(tenant_id,cluster_id) WHERE s.tenant_id=$1 AND s.source_id=$2`, tenant, expected.SourceID).Scan(&status, &authRef, &credential, &current.Revision, &typ, &backend, &mapping, &clusterUID, &active)
		if err != nil {
			return err
		}
		if status != "active" || !active {
			return nil
		}
		explicitMaterial := materialAuthRef != "" || materialRevision != 0
		if explicitMaterial && (materialAuthRef != authRef || materialRevision < 1 || materialRevision != credential) {
			return errSP04RegistrationPending
		}
		if typ != expected.SourceType || backend != expected.BackendLogicalID || (cluster != "" && clusterUID != cluster) || current.Revision < expected.Revision {
			return errSP04RegistrationPending
		}
		if json.Unmarshal(mapping, &current.ScopeMapping) != nil {
			return errSP04RegistrationPending
		}
		if current.Revision != expected.Revision {
			var oldAuth string
			var oldCredential int64
			var raw []byte
			if err := tx.QueryRow(ctx, `SELECT auth_ref,credential_revision,scope FROM platform.source_registration_revisions WHERE tenant_id=$1 AND source_id=$2 AND revision=$3`, tenant, expected.SourceID, expected.Revision).Scan(&oldAuth, &oldCredential, &raw); err != nil {
				return err
			}
			var old struct {
				Type    string            `json:"source_type"`
				Backend string            `json:"backend_logical_id"`
				Cluster string            `json:"cluster_uid"`
				Mapping datascope.Mapping `json:"data_scope_mapping"`
			}
			if json.Unmarshal(raw, &old) != nil || (!explicitMaterial && (oldAuth != authRef || oldCredential != credential)) || old.Type != typ || old.Backend != backend || (cluster != "" && old.Cluster != cluster) || !withinRuntimeScope(old.Mapping, current.ScopeMapping) || !withinRuntimeScope(expected.ScopeMapping, current.ScopeMapping) {
				return errSP04RegistrationPending
			}
		} else if expected.SourceType != "kubernetes" {
			configured, _ := json.Marshal(expected.ScopeMapping)
			registered, _ := json.Marshal(current.ScopeMapping)
			if !bytes.Equal(configured, registered) {
				return errSP04RegistrationPending
			}
		}
		enabled = true
		return nil
	})
	return current, enabled, err
}

// verifySourceCredentialMaterial binds the registration's credential
// reference to the material the collector actually reads. A /v2 envelope that
// disagrees with the declared reference proves wrong material and stops the
// source; undeclared or unreadable files stay unverifiable and are reported
// as observations instead of trusted.
func verifySourceCredentialMaterial(ctx context.Context, pool persistence.TxBeginner, tenant, sourceID, file, authRef string, credentialRevision, sourceRevision int64) error {
	parsedTenant, err := uuid.Parse(tenant)
	if err != nil {
		return errSP04RegistrationPending
	}
	parsedSource, err := uuid.Parse(sourceID)
	if err != nil {
		return errSP04RegistrationPending
	}
	binding, readErr := readCredentialBinding(file)
	if readErr == nil && binding.SchemaVersion == "ops-source-http-credentials/v2" && (binding.AuthRef != authRef || binding.Revision != credentialRevision) {
		return errSP04RegistrationPending
	}
	state, reason := "verified", "credential_binding_matched"
	switch {
	case readErr != nil:
		state, reason = "unavailable", "credential_file_unreadable"
	case binding.SchemaVersion != "ops-source-http-credentials/v2":
		state, reason = "undeclared", "credential_binding_undeclared"
	}
	return recordSourceCredentialObservation(ctx, pool, parsedTenant, parsedSource, sourceRevision, credentialRevision, authRef, binding.Digest, state, reason)
}

// recordSourceCredentialObservation appends a runtime proof of which material
// revision the worker is on. Rows are written on change or as a 30-second
// heartbeat so the list API can distinguish a recorded rotation from an
// effective one without granting any query admission.
func recordSourceCredentialObservation(ctx context.Context, pool persistence.TxBeginner, tenant, sourceID uuid.UUID, sourceRevision, credentialRevision int64, authRef, digest, state, reason string) error {
	return persistence.WithTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		var priorRevision, priorSourceRevision int64
		var priorState, priorDigest string
		var fresh bool
		err := tx.QueryRow(ctx, `SELECT source_revision,credential_revision,state,material_digest,observed_at>now()-interval '30 seconds' FROM platform.source_credential_observations WHERE tenant_id=$1 AND source_id=$2 ORDER BY observed_at DESC LIMIT 1`, tenant, sourceID).Scan(&priorSourceRevision, &priorRevision, &priorState, &priorDigest, &fresh)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && priorSourceRevision == sourceRevision && priorRevision == credentialRevision && priorState == state && priorDigest == digest && fresh {
			return nil
		}
		_, err = tx.Exec(ctx, `INSERT INTO platform.source_credential_observations(tenant_id,observation_id,source_id,source_revision,credential_revision,auth_ref,material_digest,state,reason,observed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			tenant, uuid.Must(uuid.NewV7()), sourceID, sourceRevision, credentialRevision, authRef, digest, state, reason, time.Now().UTC())
		return err
	})
}

func withinRuntimeScope(ceiling, current datascope.Mapping) bool {
	if ceiling.NativeTenant != current.NativeTenant {
		return false
	}
	for label, value := range ceiling.RequiredLabels {
		if current.RequiredLabels[label] != value {
			return false
		}
	}
	for dimension, values := range current.Scopes {
		allowed, ok := ceiling.Scopes[dimension]
		if !ok {
			return false
		}
		for _, value := range values {
			if !slices.Contains(allowed, value) {
				return false
			}
		}
	}
	// Removing a declared dimension must not turn a restricted query into a broadcast.
	for dimension, values := range ceiling.Scopes {
		if len(values) > 0 && len(current.Scopes[dimension]) == 0 {
			return false
		}
	}
	return true
}
