package integration

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/analytics"
	"ops-platform/internal/assistant"
	"ops-platform/internal/auth"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/investigation"
	"ops-platform/internal/investigation/tools"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/persistence"
)

// Real admission, job persistence and API runtime RLS: rotating credentials or
// disabling a connection cannot change an earlier job's frozen model/key.
func TestModelJobCredentialRotationAndDisable(t *testing.T) {
	ctx, db, _, b, repo, jobs := assistantExtendedFixture(t)
	ref := "model-test/v1@sha256:" + strings.Repeat("a", 64)
	if _, err := db.ExecContext(ctx, `INSERT INTO investigation.assistant_worker_capabilities
(tenant_id,worker_id,model_profile_version,catalog_version,expires_at)
VALUES($1,'model-test',$2,'assistant-tools/v2',clock_timestamp()+interval '5 minutes')`, b.TenantID, ref); err != nil {
		t.Fatal(err)
	}
	admit := repo.Admit
	repo.Admit = func(ctx context.Context, c assistant.Conversation, s string) (assistant.Admission, error) {
		a, err := admit(ctx, c, s)
		a.ModelConnectionRequired = true
		a.ModelProfileVersion = ref
		return a, err
	}
	protector := &fixtureModelProtector{}
	sealer := modelconnection.SealerFromProtector(protector)
	id := uuid.New()
	envelope, err := sealer.Seal(ctx, b.TenantID, id, []byte("fixture-key-original"))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(envelope)
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.model_connections
(tenant_id,connection_id,base_url,model_id,credential_envelope,enabled,connection_state,admission_state,admission_profile_reference,admission_evidence_digest,admission_evaluated_at,created_by,updated_by)
VALUES($1,$2,'http://127.0.0.1:11434/v1','fixture-model',$3,true,'passed','admitted',$4,$5,clock_timestamp(),'assistant-owner','assistant-owner')`, b.TenantID, id, raw, ref, "sha256:"+strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE platform.model_connections SET context_value=16384 WHERE tenant_id=$1 AND connection_id=$2`, b.TenantID, id); err != nil {
		t.Fatal(err)
	}
	submit := func(key string) (assistant.Turn, error) {
		c, e := repo.Create(ctx, assistant.Conversation{TenantID: b.TenantID, OwnerSubject: "assistant-owner", Title: key, Mode: "data_query", AuthorizationDomain: "operational", ClusterUID: b.ClusterUID, Binding: assistant.ConversationBinding{Timezone: "UTC", Selection: analytics.Selection{Namespaces: []string{"apps"}}}})
		if e != nil {
			return assistant.Turn{}, e
		}
		return repo.Submit(ctx, b.TenantID, c.ConversationID, c.OwnerSubject, key, assistant.SubmitMessage{Message: "统计告警", ExpectedConversationRevision: 1})
	}
	old, e := submit("before-rotation")
	if e != nil {
		t.Fatal(e)
	}
	read := func(jobID uuid.UUID, expected string) {
		t.Helper()
		e := persistence.WithTenantTx(ctx, repo.Pool, b.TenantID, func(tx pgx.Tx) error {
			key, configured, e := modelconnection.CredentialForJob(ctx, tx, sealer, b.TenantID, jobID, ref)
			if e != nil {
				return e
			}
			if !configured || string(key) != expected {
				t.Fatal("job did not retain its own credential version")
			}
			limit, e := modelconnection.ContextForJob(ctx, tx, b.TenantID, jobID)
			want := 16384
			if expected == "fixture-key-rotated" {
				want = 8192
			}
			if e != nil || limit == nil || *limit != want {
				t.Fatal("job context limit was not frozen")
			}
			if _, _, e = modelconnection.CredentialForJob(ctx, tx, sealer, b.TenantID, jobID, "wrong-profile"); !errors.Is(e, modelconnection.ErrSealedCredential) {
				t.Fatal("mismatched profile accepted")
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
		job, e := jobs.Get(ctx, b.TenantID, jobID)
		if e != nil || job.Assistant.ModelProfileVersion != ref {
			t.Fatal("frozen job profile changed")
		}
	}
	read(old.JobID, "fixture-key-original")
	// The actual mTLS Job API discloses only this live job's frozen key.
	lease, e := jobs.Claim(ctx, b.TenantID, "model-key-worker", time.Minute)
	if e != nil || lease.JobID != old.JobID {
		t.Fatal("claim old job", e)
	}
	job, e := jobs.Get(ctx, b.TenantID, old.JobID)
	if e != nil {
		t.Fatal(e)
	}
	files := sp06Certificates(t, t.TempDir())
	ca, _ := os.ReadFile(files["ca.pem"])
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(ca)
	crlRaw, _ := os.ReadFile(files["crl.pem"])
	block, _ := pem.Decode(crlRaw)
	crl, _ := x509.ParseRevocationList(block.Bytes)
	workload, _ := auth.NewWorkloadIdentity("sp06-test", "ops-investigator")
	signer := investigation.ContextSigner{Transit: newNativeTestTransit(t), Key: "native-action-key"}
	defs, e := tools.ForJob(job)
	if e != nil {
		t.Fatal(e)
	}
	token, e := signer.IssueRegistered(ctx, jobs, job, lease, "platform-job-api", workload.URI, tools.Names(defs))
	if e != nil {
		t.Fatal(e)
	}
	apiJobs := jobs
	apiJobs.Pool = repo.Pool
	h := &httpapi.InvestigationHandlers{Repository: apiJobs, Signer: signer, ModelCredentialSealer: sealer, Trust: auth.WorkloadTrust{Roots: roots, Allowed: []auth.WorkloadIdentity{workload}, RevocationList: crl, CRLFetchedAt: time.Now()}}
	server := httptest.NewUnstartedServer(h.InternalHandler())
	certificate, _ := tls.LoadX509KeyPair(files["ops-api.pem"], files["ops-api.key"])
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{certificate}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots}
	server.StartTLS()
	defer server.Close()
	clientCert, _ := tls.LoadX509KeyPair(files["ops-investigator.pem"], files["ops-investigator.key"])
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, Certificates: []tls.Certificate{clientCert}, ServerName: "ops-api.sp06-test.svc.cluster.local"}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	checkHTTP := func(path, bearer string, want int) {
		t.Helper()
		req, _ := http.NewRequest("GET", server.URL+"/internal/v1/investigations/"+path+"/model-credential", nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("runtime credential status %d, want %d", resp.StatusCode, want)
		}
		if want == 200 {
			var body struct {
				Data struct {
					Source           string
					APIKey           string
					ProfileReference string
					ContextWindow    int
				}
			}
			if json.Unmarshal(raw, &body) != nil || body.Data.APIKey != "fixture-key-original" || body.Data.ProfileReference != ref || body.Data.ContextWindow != 16384 || resp.Header.Get("Cache-Control") != "no-store" {
				t.Fatal("runtime credential binding failed")
			}
		}
	}
	checkHTTP(old.JobID.String(), token, 200)
	checkHTTP(old.JobID.String(), "invalid", 403)
	checkHTTP(uuid.NewString(), token, 403)
	envelope, e = sealer.Seal(ctx, b.TenantID, id, []byte("fixture-key-rotated"))
	if e != nil {
		t.Fatal(e)
	}
	raw, _ = json.Marshal(envelope)
	if _, e = db.ExecContext(ctx, `UPDATE platform.model_connections SET credential_envelope=$3,credential_revision=2,revision=2,context_value=8192 WHERE tenant_id=$1 AND connection_id=$2`, b.TenantID, id, raw); e != nil {
		t.Fatal(e)
	}
	newer, e := submit("after-rotation")
	if e != nil {
		t.Fatal(e)
	}
	// A provider reporting a larger maximum must not widen the manual limit.
	maximum := 65536
	e = persistence.WithTenantTx(ctx, repo.Pool, b.TenantID, func(tx pgx.Tx) error {
		return modelconnection.RecordTestResult(ctx, tx, b.TenantID, id, "passed", time.Now(), nil, uuid.New(), &maximum, "provider_reported", &maximum)
	})
	if e != nil {
		t.Fatal(e)
	}
	var configuredLimit int
	var configuredSource string
	if e = db.QueryRowContext(ctx, `SELECT context_value,context_source FROM platform.model_connections WHERE tenant_id=$1 AND connection_id=$2`, b.TenantID, id).Scan(&configuredLimit, &configuredSource); e != nil || configuredLimit != 8192 || configuredSource != "administrator_entered" {
		t.Fatal("retest widened the configured context limit", e)
	}
	read(old.JobID, "fixture-key-original")
	read(newer.JobID, "fixture-key-rotated")
	checkHTTP(old.JobID.String(), token, 200)
	if _, e = db.ExecContext(ctx, `UPDATE platform.model_connections SET enabled=false,revision=3 WHERE tenant_id=$1 AND connection_id=$2`, b.TenantID, id); e != nil {
		t.Fatal(e)
	}
	if _, e = submit("after-disable"); !errors.Is(e, investigation.ErrDenied) {
		t.Fatalf("disabled connection admission: %v", e)
	}
	read(old.JobID, "fixture-key-original")
	read(newer.JobID, "fixture-key-rotated")
	// Runtime roles may not mutate or read another tenant's frozen credentials.
	checkHTTP(old.JobID.String(), token, 200)
	var total int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM investigation.jobs WHERE tenant_id=$1`, b.TenantID).Scan(&total); err != nil || total != 2 {
		t.Fatal("refused admission left a queued job", err)
	}
	e = persistence.WithTenantTx(ctx, repo.Pool, uuid.New(), func(tx pgx.Tx) error {
		_, configured, e := modelconnection.CredentialForJob(ctx, tx, sealer, b.TenantID, old.JobID, ref)
		if configured {
			t.Fatal("cross-tenant credential disclosure")
		}
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.ExecContext(ctx, `UPDATE platform.model_job_credentials SET profile_reference='changed' WHERE tenant_id=$1`, b.TenantID); e == nil {
		t.Fatal("immutable snapshot changed")
	}
}
