package jobtemplate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/action"
	"ops-platform/internal/audit"
	"ops-platform/internal/auth"
	"ops-platform/internal/graph"
	"ops-platform/internal/persistence"
)

// Service stores and previews controlled job templates on the platform pool.
type Service struct {
	Pool persistence.TxBeginner
}

func NewService(pool persistence.TxBeginner) (*Service, error) {
	if pool == nil {
		return nil, errors.New("jobtemplate service requires a pool")
	}
	return &Service{Pool: pool}, nil
}

type Template struct {
	TenantID      uuid.UUID   `json:"tenantId"`
	TemplateID    uuid.UUID   `json:"templateId"`
	ClusterUID    string      `json:"clusterUid"`
	Name          string      `json:"name"`
	Kind          string      `json:"kind"`
	Namespace     string      `json:"namespace"`
	LatestVersion int         `json:"latestVersion"`
	Status        string      `json:"status"`
	Revision      int64       `json:"revision"`
	Parameters    []ParamSpec `json:"parameters"`
	CreatedBy     string      `json:"createdBy"`
	CreatedAt     time.Time   `json:"createdAt"`
	UpdatedAt     time.Time   `json:"updatedAt"`
}

type CreateRequest struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace"`
	ClusterUID string `json:"clusterUid"`
	Status     string `json:"status"`
}

type ReviseRequest struct {
	ExpectedRevision int64  `json:"expectedRevision"`
	Name             string `json:"name"`
	Kind             string `json:"kind"`
	Namespace        string `json:"namespace"`
	Status           string `json:"status"`
}

type PreviewRequest struct {
	Version int             `json:"version"`
	Target  PreviewTargetIn `json:"target"`
	Params  map[string]any  `json:"params"`
}

type PreviewTargetIn struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type Preview struct {
	SchemaVersion string         `json:"schemaVersion"`
	TemplateID    uuid.UUID      `json:"templateId"`
	Version       int            `json:"version"`
	Status        string         `json:"status"`
	Target        PreviewTarget  `json:"target"`
	Scope         PreviewScope   `json:"scope"`
	Params        map[string]any `json:"params"`
	Command       string         `json:"command"`
	Risk          action.Risk    `json:"risk"`
	// The preview is advisory text only: it never creates or dispatches an
	// execution, and the operator must enter and confirm the actual command.
	ExecutesNothing bool `json:"executesNothing"`
}

type PreviewTarget struct {
	CanonicalID string `json:"canonicalId"`
	Name        string `json:"name"`
	Namespace   string `json:"namespace"`
	ClusterUID  string `json:"clusterUid"`
}

type PreviewScope struct {
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace"`
}

// with mirrors the controlled-execution session gate: a verified operator
// context inside a tenant transaction with the native session proof rechecked.
func (s *Service) with(ctx context.Context, a auth.RequestContext, f func(pgx.Tx) error) error {
	if s.Pool == nil || a.Subject == "" || a.TenantID == uuid.Nil || !slices.Contains(a.Roles, auth.Operator) || !time.Now().Before(a.TokenExpiresAt) {
		return ErrDenied
	}
	return persistence.WithTenantTx(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if native, ok := auth.NativeSessionFromContext(ctx); ok {
			session := native.Session
			var active bool
			if session.TenantID != a.TenantID || session.Subject != a.Subject || session.MustReenrollMFA {
				return ErrDenied
			}
			if err := tx.QueryRow(ctx, `SELECT identity.mfa_session_proof($1,$2,$3,$4,$5)`, session.TenantID, session.UserID, session.SessionID, session.CredentialVersion, session.SessionVersion).Scan(&active); err != nil {
				return err
			}
			if !active {
				return ErrDenied
			}
		}
		return f(tx)
	})
}

// clusterAuthority resolves the caller's live scope on one cluster. It fails
// closed for unknown or inactive clusters and non-operators.
func clusterAuthority(ctx context.Context, tx pgx.Tx, a auth.RequestContext, clusterUID, namespace string) (graph.Scope, error) {
	scope, err := graph.EffectiveTx(ctx, tx, a.TenantID.String(), a.Subject, clusterUID, true)
	if err != nil {
		return graph.Scope{}, ErrDenied
	}
	if !scope.ClusterScoped && !slices.Contains(scope.Namespaces, namespace) {
		return graph.Scope{}, ErrDenied
	}
	return scope, nil
}

func requestDigest(parts ...any) persistence.Digest {
	raw, err := json.Marshal(parts)
	if err != nil {
		raw = []byte("jobtemplate-digest-error")
	}
	sum := sha256.Sum256(raw)
	return persistence.Digest("sha256:" + hex.EncodeToString(sum[:]))
}

func storeResponse(ctx context.Context, tx pgx.Tx, decision persistence.Decision, out any, status int) error {
	body, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return persistence.Complete(ctx, tx, decision.Lease, persistence.StoredResponse{Status: status, ContentType: "application/json", Body: body})
}

func isConflict(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "unique") || strings.Contains(message, "duplicate key") || strings.Contains(message, "violates foreign key")
}

func validateContent(name, kind, namespace, status string) error {
	if ValidateName(name) != nil {
		return ErrInvalid
	}
	if _, ok := specsForKind(kind); !ok {
		return ErrInvalid
	}
	if ValidateNamespace(namespace) != nil {
		return ErrInvalid
	}
	if status != StatusDraft && status != StatusPublished {
		return ErrInvalid
	}
	return nil
}

// Create saves a template identity with its first immutable version.
func (s *Service) Create(ctx context.Context, a auth.RequestContext, in CreateRequest, key string) (Template, error) {
	out := Template{}
	if err := validateContent(in.Name, in.Kind, in.Namespace, in.Status); err != nil {
		return out, err
	}
	if in.ClusterUID == "" || len(in.ClusterUID) > 512 {
		return out, ErrInvalid
	}
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		if _, err := clusterAuthority(ctx, tx, a, in.ClusterUID, in.Namespace); err != nil {
			return err
		}
		decision, err := persistence.Begin(ctx, tx, persistence.Scope{TenantID: a.TenantID, Subject: a.Subject, Operation: "create-job-template"}, key, requestDigest(in))
		if err != nil {
			return err
		}
		if decision.Kind == persistence.DecisionReplay {
			return json.Unmarshal(decision.Response.Body, &out)
		}
		if decision.Kind != persistence.DecisionProceed {
			return ErrConflict
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO platform.job_templates(tenant_id,template_id,cluster_uid,name,kind,namespace,latest_version,revision,created_by) VALUES($1,$2,$3,$4,$5,$6,1,1,$7)`, a.TenantID, id, in.ClusterUID, in.Name, in.Kind, in.Namespace, a.Subject); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform.job_template_versions(tenant_id,template_id,version,name,kind,namespace,status,created_by) VALUES($1,$2,1,$3,$4,$5,$6,$7)`, a.TenantID, id, in.Name, in.Kind, in.Namespace, in.Status, a.Subject); err != nil {
			return err
		}
		template, err := loadTemplate(ctx, tx, a.TenantID, id)
		if err != nil {
			return err
		}
		if err := appendAudit(ctx, tx, a, id, "job.template_saved", map[string]any{"version": 1, "status": in.Status, "kind": in.Kind, "namespace": in.Namespace}); err != nil {
			return err
		}
		if err := storeResponse(ctx, tx, decision, template, 201); err != nil {
			return err
		}
		out = template
		return nil
	})
	if err != nil && isConflict(err) {
		return Template{}, ErrConflict
	}
	return out, err
}

// Revise appends a new immutable version; the previous versions and any
// historical binding keep their original content.
func (s *Service) Revise(ctx context.Context, a auth.RequestContext, templateID uuid.UUID, in ReviseRequest, key string) (Template, error) {
	out := Template{}
	if templateID == uuid.Nil || in.ExpectedRevision < 1 {
		return out, ErrInvalid
	}
	if err := validateContent(in.Name, in.Kind, in.Namespace, in.Status); err != nil {
		return out, err
	}
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		var clusterUID, name, kind, namespace string
		var latest int
		var revision int64
		err := tx.QueryRow(ctx, `SELECT cluster_uid,name,kind,namespace,latest_version,revision FROM platform.job_templates WHERE tenant_id=$1 AND template_id=$2 FOR UPDATE`, a.TenantID, templateID).Scan(&clusterUID, &name, &kind, &namespace, &latest, &revision)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := clusterAuthority(ctx, tx, a, clusterUID, namespace); err != nil {
			return err
		}
		if _, err := clusterAuthority(ctx, tx, a, clusterUID, in.Namespace); err != nil {
			return err
		}
		decision, err := persistence.Begin(ctx, tx, persistence.Scope{TenantID: a.TenantID, Subject: a.Subject, Operation: "revise-job-template"}, key, requestDigest(templateID, in))
		if err != nil {
			return err
		}
		if decision.Kind == persistence.DecisionReplay {
			return json.Unmarshal(decision.Response.Body, &out)
		}
		if decision.Kind != persistence.DecisionProceed {
			return ErrConflict
		}
		if revision != in.ExpectedRevision {
			return ErrConflict
		}
		next := latest + 1
		if _, err := tx.Exec(ctx, `INSERT INTO platform.job_template_versions(tenant_id,template_id,version,name,kind,namespace,status,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, a.TenantID, templateID, next, in.Name, in.Kind, in.Namespace, in.Status, a.Subject); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE platform.job_templates SET name=$3,kind=$4,namespace=$5,latest_version=$6,revision=revision+1,updated_at=clock_timestamp() WHERE tenant_id=$1 AND template_id=$2 AND revision=$7`, a.TenantID, templateID, in.Name, in.Kind, in.Namespace, next, in.ExpectedRevision); err != nil {
			return err
		}
		template, err := loadTemplate(ctx, tx, a.TenantID, templateID)
		if err != nil {
			return err
		}
		if err := appendAudit(ctx, tx, a, templateID, "job.template_saved", map[string]any{"version": next, "previousVersion": latest, "status": in.Status, "expectedRevision": in.ExpectedRevision}); err != nil {
			return err
		}
		if err := storeResponse(ctx, tx, decision, template, 200); err != nil {
			return err
		}
		out = template
		return nil
	})
	return out, err
}

// List returns the caller-authorized templates of one cluster, newest content
// per row, with the parameter contract of each kind.
func (s *Service) List(ctx context.Context, a auth.RequestContext, clusterUID string) ([]Template, error) {
	if clusterUID == "" || len(clusterUID) > 512 {
		return nil, ErrInvalid
	}
	templates := []Template{}
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		// The list only contains namespaces the caller's live grant covers;
		// visibility is decided here, never by the client.
		scope, err := graph.EffectiveTx(ctx, tx, a.TenantID.String(), a.Subject, clusterUID, true)
		if err != nil {
			return ErrDenied
		}
		rows, err := tx.Query(ctx, `SELECT t.template_id,t.cluster_uid,t.name,t.kind,t.namespace,t.latest_version,v.status,t.revision,t.created_by,t.created_at,t.updated_at FROM platform.job_templates t JOIN platform.job_template_versions v ON v.tenant_id=t.tenant_id AND v.template_id=t.template_id AND v.version=t.latest_version WHERE t.tenant_id=$1 AND t.cluster_uid=$2 ORDER BY t.name,t.template_id`, a.TenantID, clusterUID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			template := Template{TenantID: a.TenantID}
			if err := rows.Scan(&template.TemplateID, &template.ClusterUID, &template.Name, &template.Kind, &template.Namespace, &template.LatestVersion, &template.Status, &template.Revision, &template.CreatedBy, &template.CreatedAt, &template.UpdatedAt); err != nil {
				return err
			}
			if !scope.ClusterScoped && !slices.Contains(scope.Namespaces, template.Namespace) {
				continue
			}
			template.Parameters, _ = specsForKind(template.Kind)
			templates = append(templates, template)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return templates, nil
}

// Preview composes the advisory command for one published version against a
// concrete target the caller is authorized to see. It writes an audit record
// and nothing else: no execution, acknowledgement or assessment is created.
func (s *Service) Preview(ctx context.Context, a auth.RequestContext, templateID uuid.UUID, in PreviewRequest) (Preview, error) {
	out := Preview{}
	if templateID == uuid.Nil {
		return out, ErrInvalid
	}
	if in.Target.Namespace == "" || in.Target.Name == "" {
		return out, ErrInvalid
	}
	if name, ok := in.Params["name"].(string); !ok || name != in.Target.Name {
		return out, ErrInvalid
	}
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		version := in.Version
		if version < 1 {
			if err := tx.QueryRow(ctx, `SELECT latest_version FROM platform.job_templates WHERE tenant_id=$1 AND template_id=$2`, a.TenantID, templateID).Scan(&version); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrNotFound
				}
				return err
			}
		}
		var kind, namespace, status string
		err := tx.QueryRow(ctx, `SELECT kind,namespace,status FROM platform.job_template_versions WHERE tenant_id=$1 AND template_id=$2 AND version=$3`, a.TenantID, templateID, version).Scan(&kind, &namespace, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != StatusPublished {
			return ErrConflict
		}
		if in.Target.Namespace != namespace {
			return ErrInvalid
		}
		command, err := Compose(kind, in.Params, namespace)
		if err != nil {
			return err
		}
		var clusterUID, canonicalID string
		err = tx.QueryRow(ctx, `SELECT c.cluster_uid,e.canonical_id FROM platform.resource_entities e JOIN platform.cluster_registrations c USING(tenant_id,cluster_id) WHERE e.tenant_id=$1 AND c.cluster_uid=(SELECT cluster_uid FROM platform.job_templates WHERE tenant_id=$1 AND template_id=$2) AND c.status='active' AND e.kind='Pod' AND e.namespace=$3 AND e.name=$4 AND e.deleted_at IS NULL`, a.TenantID, templateID, namespace, in.Target.Name).Scan(&clusterUID, &canonicalID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		scope, err := clusterAuthority(ctx, tx, a, clusterUID, namespace)
		if err != nil {
			return err
		}
		if !scope.Allows(canonicalID, namespace) {
			return ErrDenied
		}
		out = Preview{
			SchemaVersion:   "job-template-preview/v1",
			TemplateID:      templateID,
			Version:         version,
			Status:          status,
			Target:          PreviewTarget{CanonicalID: canonicalID, Name: in.Target.Name, Namespace: namespace, ClusterUID: clusterUID},
			Scope:           PreviewScope{Cluster: clusterUID, Namespace: namespace},
			Params:          in.Params,
			Command:         command,
			Risk:            action.Classify(command),
			ExecutesNothing: true,
		}
		return appendAudit(ctx, tx, a, templateID, "job.template_previewed", map[string]any{"version": version, "commandDigest": commandDigest(command), "targetCanonicalId": canonicalID})
	})
	return out, err
}

func loadTemplate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (Template, error) {
	template := Template{TenantID: tenant}
	err := tx.QueryRow(ctx, `SELECT t.template_id,t.cluster_uid,t.name,t.kind,t.namespace,t.latest_version,v.status,t.revision,t.created_by,t.created_at,t.updated_at FROM platform.job_templates t JOIN platform.job_template_versions v ON v.tenant_id=t.tenant_id AND v.template_id=t.template_id AND v.version=t.latest_version WHERE t.tenant_id=$1 AND t.template_id=$2`, tenant, id).Scan(&template.TemplateID, &template.ClusterUID, &template.Name, &template.Kind, &template.Namespace, &template.LatestVersion, &template.Status, &template.Revision, &template.CreatedBy, &template.CreatedAt, &template.UpdatedAt)
	if err == nil {
		template.Parameters, _ = specsForKind(template.Kind)
	}
	return template, err
}

func appendAudit(ctx context.Context, tx pgx.Tx, a auth.RequestContext, id uuid.UUID, kind string, payload map[string]any) error {
	_, err := audit.Append(ctx, tx, audit.Entry{TenantID: a.TenantID, RecordID: uuid.Must(uuid.NewV7()), EntityID: id, EntityKind: "job_template", Subject: a.Subject, EventType: kind, Payload: payload})
	return err
}

func commandDigest(command string) string {
	sum := sha256.Sum256([]byte(command))
	return "sha256:" + hex.EncodeToString(sum[:])
}
