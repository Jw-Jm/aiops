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
		current, enabled, err := currentSP04Binding(bounded, pool, expected, cluster.ClusterUID)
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
		current, enabled, err := currentSP04Binding(bounded, pool, expected, "")
		if err != nil {
			return err
		}
		if !enabled {
			continue
		}
		source.Binding = current
		sources = append(sources, source)
	}
	c.Clusters, c.Sources = clusters, sources
	return nil
}

func currentSP04Binding(ctx context.Context, pool persistence.TxBeginner, expected evidence.Binding, cluster string) (current evidence.Binding, enabled bool, err error) {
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
			if json.Unmarshal(raw, &old) != nil || oldAuth != authRef || oldCredential != credential || old.Type != typ || old.Backend != backend || (cluster != "" && old.Cluster != cluster) || !withinRuntimeScope(old.Mapping, current.ScopeMapping) || !withinRuntimeScope(expected.ScopeMapping, current.ScopeMapping) {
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
