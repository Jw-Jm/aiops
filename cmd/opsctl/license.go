package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"ops-platform/internal/license"
	"ops-platform/internal/strictjson"
)

type licenseRequest struct {
	SchemaVersion string `json:"schemaVersion"`
	Product       string `json:"product"`
	ClusterUID    string `json:"clusterUID"`
}

func actualLicenseCluster(ctx context.Context, kubeContext string) (string, error) {
	if kubeContext == "" {
		return "", errors.New("explicit Kubernetes context required")
	}
	raw, err := exec.CommandContext(ctx, "kubectl", "--context", kubeContext, "get", "namespace", "kube-system", "-o", "jsonpath={.metadata.uid}").Output()
	if err != nil {
		return "", errors.New("IDENTITY_UNAVAILABLE: unable to read real deployment cluster")
	}
	id, err := uuid.Parse(strings.TrimSpace(string(raw)))
	if err != nil || id == uuid.Nil {
		return "", errors.New("IDENTITY_UNAVAILABLE: invalid native cluster UID")
	}
	return id.String(), nil
}
func writeLicenseOutput(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("output already exists or cannot be created")
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}
func readLicenseToken(path string) (string, error) {
	raw, err := readBoundedFile(path, license.MaxTokenBytes+1)
	if err != nil {
		return "", errors.New("license file unavailable or too large")
	}
	return strings.TrimSpace(string(raw)), nil
}
func verifyLicenseFile(ctx context.Context, kubeContext, path string) (*license.Payload, error) {
	token, err := readLicenseToken(path)
	if err != nil {
		return nil, err
	}
	return verifyLicenseToken(ctx, kubeContext, token)
}
func verifyLicenseToken(ctx context.Context, kubeContext, token string) (*license.Payload, error) {
	uid, err := actualLicenseCluster(ctx, kubeContext)
	if err != nil {
		return nil, err
	}
	trust, err := license.BuiltinTrust()
	if err != nil {
		return nil, err
	}
	status, p, rejection := license.Evaluate(trust, token, uid, true)
	if status != license.StatusActive {
		return nil, rejection
	}
	return p, nil
}

func runLicense(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "restore" {
		return runLicenseRestore(ctx, args[1:], stdout, stderr)
	}
	if len(args) == 0 {
		return errors.New("license requires request, issue, verify or restore")
	}
	operation := args[0]
	f := flag.NewFlagSet("opsctl license "+operation, flag.ContinueOnError)
	f.SetOutput(stderr)
	kubeContext := f.String("context", "", "explicit deployment Kubernetes context")
	file := f.String("file", "", "external license file")
	request := f.String("request", "", "public cluster request JSON")
	key := f.String("signing-key", "", "issuer-only external private Ed25519 key")
	output := f.String("output", "", "new output file; existing issued license is reused")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected license arguments")
	}
	switch operation {
	case "request":
		if *output == "" || *file != "" || *request != "" || *key != "" {
			return errors.New("request requires --context and --output only")
		}
		uid, err := actualLicenseCluster(ctx, *kubeContext)
		if err != nil {
			return err
		}
		raw, _ := json.MarshalIndent(licenseRequest{SchemaVersion: "cluster-license-request/v1", Product: license.Product, ClusterUID: uid}, "", "  ")
		if err = writeLicenseOutput(*output, append(raw, '\n')); err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(map[string]string{"clusterUID": uid, "request": *output})
	case "issue":
		if *request == "" || *key == "" || *output == "" || *kubeContext != "" || *file != "" {
			return errors.New("issue requires --request --signing-key --output only")
		}
		info, err := os.Stat(*key)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || !outsideGitTree(*key) {
			return errors.New("issuer private key must be a private regular file outside Git")
		}
		raw, err := readBoundedFile(*key, 16384)
		if err != nil {
			return errors.New("issuer key unavailable")
		}
		block, rest := pem.Decode(raw)
		if block == nil || block.Type != "PRIVATE KEY" || len(strings.TrimSpace(string(rest))) != 0 {
			return errors.New("issuer key must be PKCS8 PEM")
		}
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return errors.New("issuer key invalid")
		}
		priv, ok := parsed.(ed25519.PrivateKey)
		if !ok {
			return errors.New("issuer key must be Ed25519")
		}
		raw, err = readBoundedFile(*request, 16384)
		if err != nil {
			return err
		}
		if rejection := strictjson.Scan(raw); rejection != nil {
			return rejection
		}
		var req licenseRequest
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.DisallowUnknownFields()
		if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || req.SchemaVersion != "cluster-license-request/v1" || req.Product != license.Product {
			return errors.New("license request invalid")
		}
		id, err := uuid.Parse(req.ClusterUID)
		if err != nil || id == uuid.Nil {
			return errors.New("license request cluster invalid")
		}
		pub := priv.Public().(ed25519.PublicKey)
		sum := sha256.Sum256(pub)
		kid := "license-" + hex.EncodeToString(sum[:])[:16]
		trust, err := license.BuiltinTrust()
		if err != nil {
			return err
		}
		entry, ok := trust.Lookup(kid)
		if !ok || !entry.PublicKey.Equal(pub) {
			return errors.New("issuer key is not in this release's built-in trust")
		}
		registry := filepath.Join(filepath.Dir(*key), "issued-licenses")
		if err := os.Mkdir(registry, 0700); err != nil && !os.IsExist(err) {
			return errors.New("issuer registry unavailable")
		}
		info, err = os.Lstat(registry)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return errors.New("issuer registry must be a private directory")
		}
		registered := filepath.Join(registry, id.String()+".lic")
		if existing, err := readLicenseToken(registered); err == nil {
			status, p, rejection := license.Evaluate(trust, existing, id.String(), true)
			if status != license.StatusActive {
				return rejection
			}
			if err := copyRegisteredLicense(*output, existing); err != nil {
				return err
			}
			return json.NewEncoder(stdout).Encode(map[string]any{"licenseId": p.LicenseID, "clusterUID": p.ClusterUID, "reused": true})
		} else if _, err = os.Lstat(registered); !os.IsNotExist(err) {
			return errors.New("issuer registry entry unavailable")
		}
		if existing, err := readLicenseToken(*output); err == nil {
			status, p, rejection := license.Evaluate(trust, existing, id.String(), true)
			if status != license.StatusActive {
				return rejection
			}
			if err = writeLicenseOutput(registered, []byte(existing+"\n")); err != nil {
				return err
			}
			return json.NewEncoder(stdout).Encode(map[string]any{"licenseId": p.LicenseID, "clusterUID": p.ClusterUID, "reused": true})
		} else if _, err = os.Lstat(*output); !os.IsNotExist(err) {
			return errors.New("existing output cannot be reused")
		}
		licenseID, err := uuid.NewRandomFromReader(rand.Reader)
		if err != nil {
			return err
		}
		payload := license.Payload{SchemaVersion: license.SchemaVersion, Product: license.Product, LicenseID: licenseID.String(), Issuer: entry.Issuer, ClusterUID: id.String(), Entitlement: license.EntitlementAll, Validity: license.ValidityPerpetual, IssuedAt: time.Now().UTC().Format(time.RFC3339)}
		token, err := license.SignToken(priv, kid, payload)
		if err != nil {
			return err
		}
		if err = writeLicenseOutput(registered, []byte(token+"\n")); err != nil {
			return err
		}
		if err = copyRegisteredLicense(*output, token); err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(map[string]any{"licenseId": payload.LicenseID, "clusterUID": payload.ClusterUID, "reused": false})
	case "verify":
		if *file == "" || *output != "" || *request != "" || *key != "" {
			return errors.New("verify requires --context and --file only")
		}
		p, err := verifyLicenseFile(ctx, *kubeContext, *file)
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(map[string]any{"status": license.StatusActive, "licenseId": p.LicenseID, "clusterUID": p.ClusterUID, "entitlement": p.Entitlement})
	default:
		return errors.New("unsupported license operation")
	}
}

func copyRegisteredLicense(output, token string) error {
	if existing, err := readLicenseToken(output); err == nil {
		if existing != token {
			return errors.New("output conflicts with issuer registry")
		}
		return nil
	}
	return writeLicenseOutput(output, []byte(token+"\n"))
}
