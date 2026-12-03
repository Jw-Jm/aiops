package integration

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/jobtemplate"
	"ops-platform/internal/resource"
)

// Real platform.job_templates SQL, real tenant RLS under api_runtime_role and
// the real append-only trigger. The preview path authorizes against a seeded
// inventory Pod, never against a caller claim.
func TestJobTemplatePersistenceRevisionsPreviewAndHistoricBinding(t *testing.T) {
	ctx, db, workerPool, b := sp05Database(t)
	defer workerPool.Close()
	var database string
	if err := db.QueryRowContext(ctx, `SELECT current_database()`).Scan(&database); err != nil {
		t.Fatal(err)
	}
	dsn, err := databaseURLForDatabase(os.Getenv("SP03_TEST_DATABASE_URL"), database)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, runtimePoolConfig(t, ctx, db, dsn, "api_runtime_role"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name,cluster_scopes,namespace_scopes) VALUES($1,$2,'template-cluster-operator','operator',$3,$4)`,
		b.TenantID, uuid.New(), `["`+b.ClusterID.String()+`"]`, `[{"clusterId":"`+b.ClusterID.String()+`","namespace":"apps"}]`); err != nil {
		t.Fatal(err)
	}
	canonical := resource.CanonicalID{Domain: "k8s", Tenant: b.TenantID.String(), Scope: b.ClusterUID, APIGroup: "core", Kind: "Pod", StableID: "gateway-api-7f9c"}.String()
	metadata, _ := json.Marshal(map[string]any{"sourceValues": map[string]string{"uid": "pod-uid-gateway"}})
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.resource_entities(tenant_id,canonical_id,cluster_id,kind,namespace,name,metadata,observed_at) VALUES($1,$2,$3,'Pod','apps','gateway-api-7f9c',$4,clock_timestamp())`,
		b.TenantID, canonical, b.ClusterID, metadata); err != nil {
		t.Fatal(err)
	}
	service := jobtemplate.Service{Pool: pool}
	operator := func(subject string) auth.RequestContext {
		return auth.RequestContext{TenantID: b.TenantID, Subject: subject, Roles: []auth.Role{auth.Operator}, TokenExpiresAt: time.Now().Add(30 * time.Minute)}
	}
	actor := operator("template-cluster-operator")

	created, err := service.Create(ctx, actor, jobtemplate.CreateRequest{Name: "查看容器日志", Kind: "logs", Namespace: "apps", ClusterUID: b.ClusterUID, Status: "draft"}, "create-key-1")
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if created.LatestVersion != 1 || created.Status != "draft" || created.Revision != 1 || len(created.Parameters) != 2 {
		t.Fatalf("created template shape: %+v", created)
	}
	// Same key, same request replays the stored response.
	replayed, err := service.Create(ctx, actor, jobtemplate.CreateRequest{Name: "查看容器日志", Kind: "logs", Namespace: "apps", ClusterUID: b.ClusterUID, Status: "draft"}, "create-key-1")
	if err != nil || replayed.TemplateID != created.TemplateID {
		t.Fatalf("idempotent replay: %v %+v", err, replayed)
	}
	// Same key, different request digest is a conflict.
	if _, err := service.Create(ctx, actor, jobtemplate.CreateRequest{Name: "重命名", Kind: "logs", Namespace: "apps", ClusterUID: b.ClusterUID, Status: "draft"}, "create-key-1"); !errors.Is(err, jobtemplate.ErrConflict) {
		t.Fatalf("same key different digest: %v", err)
	}
	// Duplicate name on the cluster conflicts.
	if _, err := service.Create(ctx, actor, jobtemplate.CreateRequest{Name: "查看容器日志", Kind: "logs", Namespace: "apps", ClusterUID: b.ClusterUID, Status: "draft"}, "create-key-2"); !errors.Is(err, jobtemplate.ErrConflict) {
		t.Fatalf("duplicate name: %v", err)
	}

	if _, err := service.Revise(ctx, actor, created.TemplateID, jobtemplate.ReviseRequest{ExpectedRevision: 99, Name: "查看容器日志", Kind: "logs", Namespace: "apps", Status: "published"}, "revise-key-1"); !errors.Is(err, jobtemplate.ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	revised, err := service.Revise(ctx, actor, created.TemplateID, jobtemplate.ReviseRequest{ExpectedRevision: 1, Name: "查看容器日志", Kind: "logs", Namespace: "apps", Status: "published"}, "revise-key-1")
	if err != nil {
		t.Fatalf("revise: %v", err)
	}
	if revised.LatestVersion != 2 || revised.Status != "published" || revised.Revision != 2 {
		t.Fatalf("revised template: %+v", revised)
	}
	// Historical version 1 keeps its original content; rows are append-only.
	var v1Status, v1Name string
	if err := db.QueryRowContext(ctx, `SELECT status,name FROM platform.job_template_versions WHERE tenant_id=$1 AND template_id=$2 AND version=1`, b.TenantID, created.TemplateID).Scan(&v1Status, &v1Name); err != nil || v1Status != "draft" || v1Name != "查看容器日志" {
		t.Fatalf("historic version mutated: %q %q %v", v1Status, v1Name, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE platform.job_template_versions SET status='published' WHERE tenant_id=$1 AND template_id=$2 AND version=1`, b.TenantID, created.TemplateID); err == nil {
		t.Fatal("append-only trigger did not reject version update")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM platform.job_template_versions WHERE tenant_id=$1 AND template_id=$2 AND version=1`, b.TenantID, created.TemplateID); err == nil {
		t.Fatal("append-only trigger did not reject version delete")
	}

	list, err := service.List(ctx, actor, b.ClusterUID)
	if err != nil || len(list) != 1 || list[0].LatestVersion != 2 || list[0].Status != "published" {
		t.Fatalf("list: %v %+v", err, list)
	}

	// Draft versions cannot be previewed; historical draft stays draft.
	_, err = service.Preview(ctx, actor, created.TemplateID, jobtemplate.PreviewRequest{Version: 1, Target: jobtemplate.PreviewTargetIn{Namespace: "apps", Name: "gateway-api-7f9c"}, Params: map[string]any{"name": "gateway-api-7f9c", "lines": float64(100)}})
	if err != jobtemplate.ErrConflict {
		t.Fatalf("draft preview: %v", err)
	}
	preview, err := service.Preview(ctx, actor, created.TemplateID, jobtemplate.PreviewRequest{Target: jobtemplate.PreviewTargetIn{Namespace: "apps", Name: "gateway-api-7f9c"}, Params: map[string]any{"name": "gateway-api-7f9c", "lines": float64(120)}})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Command != "kubectl logs gateway-api-7f9c -n apps --tail 120" || preview.Version != 2 || !preview.ExecutesNothing {
		t.Fatalf("preview content: %+v", preview)
	}
	if preview.Target.CanonicalID != canonical || preview.Risk.OperationRisk != "medium" {
		t.Fatalf("preview target/risk: %+v %+v", preview.Target, preview.Risk)
	}
	if _, err := service.Preview(ctx, actor, created.TemplateID, jobtemplate.PreviewRequest{Target: jobtemplate.PreviewTargetIn{Namespace: "other", Name: "gateway-api-7f9c"}, Params: map[string]any{"name": "gateway-api-7f9c", "lines": float64(120)}}); !errors.Is(err, jobtemplate.ErrInvalid) {
		t.Fatalf("namespace mismatch: %v", err)
	}
	if _, err := service.Preview(ctx, actor, created.TemplateID, jobtemplate.PreviewRequest{Target: jobtemplate.PreviewTargetIn{Namespace: "apps", Name: "missing-pod"}, Params: map[string]any{"name": "missing-pod", "lines": float64(120)}}); !errors.Is(err, jobtemplate.ErrNotFound) {
		t.Fatalf("unknown target: %v", err)
	}
	if _, err := service.Preview(ctx, actor, created.TemplateID, jobtemplate.PreviewRequest{Target: jobtemplate.PreviewTargetIn{Namespace: "apps", Name: "gateway-api-7f9c"}, Params: map[string]any{"name": "gateway-api-7f9c", "lines": float64(9)}}); !errors.Is(err, jobtemplate.ErrInvalid) {
		t.Fatalf("out-of-bounds preview: %v", err)
	}

	// A namespace-narrow operator sees and previews only their namespace.
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name,cluster_scopes,namespace_scopes) VALUES($1,$2,'template-narrow-operator','operator',$3,$4)`,
		b.TenantID, uuid.New(), `[]`, `[{"clusterId":"`+b.ClusterID.String()+`","namespace":"payments"}]`); err != nil {
		t.Fatal(err)
	}
	narrow := operator("template-narrow-operator")
	narrowList, err := service.List(ctx, narrow, b.ClusterUID)
	if err != nil || len(narrowList) != 0 {
		t.Fatalf("narrow operator saw out-of-scope templates: %v %v", narrowList, err)
	}
	if _, err := service.Preview(ctx, narrow, created.TemplateID, jobtemplate.PreviewRequest{Target: jobtemplate.PreviewTargetIn{Namespace: "apps", Name: "gateway-api-7f9c"}, Params: map[string]any{"name": "gateway-api-7f9c", "lines": float64(50)}}); !errors.Is(err, jobtemplate.ErrDenied) {
		t.Fatalf("narrow preview allowed: %v", err)
	}

	// Another tenant cannot read or preview the template.
	otherTenant := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.tenants(tenant_id,slug,display_name) VALUES($1,'job-template-other','Other')`, otherTenant); err != nil {
		t.Fatal(err)
	}
	stranger := auth.RequestContext{TenantID: otherTenant, Subject: "template-cluster-operator", Roles: []auth.Role{auth.Operator}, TokenExpiresAt: time.Now().Add(30 * time.Minute)}
	if _, err := service.List(ctx, stranger, b.ClusterUID); err == nil {
		t.Fatal("other tenant list succeeded")
	}
	if _, err := service.Preview(ctx, stranger, created.TemplateID, jobtemplate.PreviewRequest{Target: jobtemplate.PreviewTargetIn{Namespace: "apps", Name: "gateway-api-7f9c"}}); err == nil {
		t.Fatal("other tenant preview succeeded")
	}

	// The template lifecycle wrote exactly the audited events.
	var saved, previewed int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit.records WHERE tenant_id=$1 AND event_type='job.template_saved' AND entity_id=$2`, b.TenantID, created.TemplateID).Scan(&saved); err != nil || saved != 2 {
		t.Fatalf("audit saved events: %d %v", saved, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit.records WHERE tenant_id=$1 AND event_type='job.template_previewed' AND entity_id=$2`, b.TenantID, created.TemplateID).Scan(&previewed); err != nil || previewed != 1 {
		t.Fatalf("audit previewed events: %d %v", previewed, err)
	}
	// Tenant RLS holds for the runtime role: outside WithTenantTx no
	// app.tenant_id is set, so every row must be filtered away.
	var visible int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM platform.job_templates`).Scan(&visible); err != nil {
		t.Logf("direct read rejected as expected: %v", err)
	} else if visible != 0 {
		t.Fatalf("RLS leak: %d templates visible without tenant context", visible)
	}

	t.Run("ReviewReviseReplay", func(t *testing.T) {
		_, err := service.Revise(ctx, actor, created.TemplateID, jobtemplate.ReviseRequest{ExpectedRevision: 1, Name: "查看容器日志", Kind: "logs", Namespace: "apps", Status: "published"}, "revise-key-1")
		if err != nil {
			t.Fatalf("same successful revision replay rejected: %v", err)
		}
	})
	t.Run("ReviewPreviewTargetBinding", func(t *testing.T) {
		p, err := service.Preview(ctx, actor, created.TemplateID, jobtemplate.PreviewRequest{Target: jobtemplate.PreviewTargetIn{Namespace: "apps", Name: "gateway-api-7f9c"}, Params: map[string]any{"name": "some-other-pod", "lines": float64(100)}})
		if err == nil {
			t.Fatalf("accepted mismatched target: target=%s command=%s", p.Target.Name, p.Command)
		}
	})
	t.Run("ReviewReviseOldScope", func(t *testing.T) {
		p, err := service.Revise(ctx, narrow, created.TemplateID, jobtemplate.ReviseRequest{ExpectedRevision: 2, Name: "被窄授权用户移走", Kind: "logs", Namespace: "payments", Status: "published"}, "review-out-of-scope-revise")
		if !errors.Is(err, jobtemplate.ErrDenied) {
			t.Fatalf("operator who cannot list original template changed it: err=%v namespace=%s revision=%d", err, p.Namespace, p.Revision)
		}
	})
}
