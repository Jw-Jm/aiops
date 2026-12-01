package source

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// CredentialObservation reports which credential revision the runtime has
// actually proven it is running with. A recorded rotation is pending until the
// worker observes matching material; this never grants query admission.
type CredentialObservation struct {
	State              string     `json:"state"`
	Reason             string     `json:"reason"`
	SourceRevision     int64      `json:"sourceRevision"`
	CredentialRevision int64      `json:"credentialRevision"`
	MaterialDigest     string     `json:"materialDigest,omitempty"`
	ObservedAt         *time.Time `json:"observedAt"`
}

type credentialMaterial struct {
	revision int64
	state    string
	digest   string
	at       time.Time
}

// attachCredentialObservations derives the effective credential state per
// source. Kubernetes sources reuse the readonly permission receipts, which
// already bind the credential revision the collector authenticated with;
// other sources read the worker's material observations.
func attachCredentialObservations(ctx context.Context, tx pgx.Tx, tenant string, sources []SourceRegistration, now time.Time) error {
	observed := map[string]credentialMaterial{}
	rows, err := tx.Query(ctx, `SELECT s.source_id,c.credential_revision,c.state,c.material_digest,c.observed_at FROM platform.source_registrations s JOIN LATERAL(SELECT o.* FROM platform.source_credential_observations o WHERE o.tenant_id=s.tenant_id AND o.source_id=s.source_id ORDER BY o.observed_at DESC LIMIT 1)c ON true WHERE s.tenant_id=$1 AND s.source_type<>'kubernetes'`, tenant)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var material credentialMaterial
		if err := rows.Scan(&id, &material.revision, &material.state, &material.digest, &material.at); err != nil {
			rows.Close()
			return err
		}
		observed[id] = material
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	permissionMaterial := map[string]credentialMaterial{}
	rows, err = tx.Query(ctx, `SELECT s.source_id,p.credential_revision,p.checked_at FROM platform.source_registrations s JOIN LATERAL(SELECT c.* FROM platform.source_permission_checks c WHERE c.tenant_id=s.tenant_id AND c.source_id=s.source_id ORDER BY c.recorded_at DESC,c.check_id DESC LIMIT 1)p ON true WHERE s.tenant_id=$1 AND s.source_type='kubernetes'`, tenant)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var material credentialMaterial
		if err := rows.Scan(&id, &material.revision, &material.at); err != nil {
			rows.Close()
			return err
		}
		material.state = "verified"
		permissionMaterial[id] = material
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for i := range sources {
		s := &sources[i]
		out := &CredentialObservation{State: "pending", Reason: "runtime_material_unobserved", SourceRevision: s.Revision}
		switch {
		case s.Status != "active":
			out.State, out.Reason = "disabled", "registration_disabled"
		case s.SourceType == "kubernetes":
			if material, ok := permissionMaterial[s.SourceID.String()]; ok {
				out.ObservedAt = &material.at
				out.CredentialRevision = material.revision
				if material.revision == s.CredentialRevision {
					out.State, out.Reason = "effective", "readonly_check_material_bound"
				} else {
					out.Reason = "rotation_recorded_runtime_pending"
				}
			}
		default:
			if material, ok := observed[s.SourceID.String()]; ok {
				out.ObservedAt = &material.at
				out.CredentialRevision = material.revision
				// Only a digest prefix is exposed; the material itself and its full digest stay private.
				out.MaterialDigest = material.digest[:len("sha256:")+8]
				switch {
				case material.revision != s.CredentialRevision:
					out.Reason = "rotation_recorded_runtime_pending"
				case material.state == "verified" && now.Sub(material.at) <= 60*time.Second:
					out.State, out.Reason = "effective", "credential_binding_matched"
				case material.state == "verified":
					out.State, out.Reason = "stale", "credential_observation_stale"
				case material.state == "undeclared":
					out.State, out.Reason = "undeclared", "credential_binding_undeclared"
				default:
					out.State, out.Reason = "unavailable", "credential_file_unreadable"
				}
			}
		}
		s.Credential = out
	}
	return nil
}
