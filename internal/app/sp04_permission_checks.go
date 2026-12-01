package app

import (
	"context"
	"time"

	"ops-platform/internal/evidence"
	"ops-platform/internal/integrations/kubernetes"
	"ops-platform/internal/persistence"
	"ops-platform/internal/source"
)

func qualifyClusterClient(ctx context.Context, pool persistence.TxBeginner, client *kubernetes.Client, cluster SP04Cluster, binding evidence.Binding, leaseNames []string) error {
	if len(leaseNames) == 0 {
		leaseNames = []string{cluster.LeaseName}
	}
	scope := kubernetes.PermissionScope{Namespaces: append([]string(nil), cluster.Namespaces...), LeaseNamespace: cluster.LeaseNamespace, LeaseNames: append([]string(nil), leaseNames...), ClusterWatch: cluster.ClusterWatch}
	binding.Endpoint = cluster.Endpoint
	err := client.RequireCredentialCheck(func(checkCtx context.Context, pinned *kubernetes.Client, identity kubernetes.CredentialIdentity) (time.Time, error) {
		report := kubernetes.PermissionReport{State: "unknown", Reason: "credential_invalid", CheckedAt: time.Now().UTC()}
		if identity.ExpiresAt.After(time.Now().Add(15 * time.Second)) {
			report = pinned.CheckReadOnly(checkCtx, scope)
		}
		if report.State == "passed" {
			maximum := identity.ExpiresAt.Add(-15 * time.Second)
			if report.ValidUntil.After(maximum) {
				report.ValidUntil = &maximum
			}
		}
		if err := source.RecordPermissionCheck(checkCtx, pool, binding, identity, report); err != nil {
			return time.Time{}, err
		}
		if report.State != "passed" || report.ValidUntil == nil {
			return time.Time{}, kubernetes.ErrReadOnlyQualification
		}
		return *report.ValidUntil, nil
	})
	if err != nil {
		return err
	}
	return client.CheckCredential(ctx)
}
