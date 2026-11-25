package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os/exec"

	"ops-platform/internal/sealrecovery"
)

func runRestoreSeal(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	f := flag.NewFlagSet("opsctl openbao restore-seal", flag.ContinueOnError)
	f.SetOutput(stderr)
	profilePath := f.String("profile", "", "resolved installation Profile")
	backupPath := f.String("backup-file", "", "existing private static seal backup outside Git")
	namespaceUID := f.String("namespace-uid", "", "expected namespace UID")
	installation := f.String("installation-id", "", "expected installation identity")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *profilePath == "" || *backupPath == "" || *namespaceUID == "" || *installation == "" {
		return errors.New("restore-seal requires profile, backup-file, namespace-uid and installation-id")
	}
	// A restore always requires existing matching material, never a fresh key.
	backup, err := sealrecovery.LoadBackup(*backupPath)
	if err != nil {
		return err
	}
	if !outsideGitTree(*backupPath) {
		return errors.New("static seal backup must remain outside Git")
	}
	p, err := readResolvedProfile(*profilePath)
	if err != nil {
		return err
	}
	actual, err := actualLicenseCluster(ctx, p.Kubernetes.Context)
	if err != nil {
		return err
	}
	if actual != p.Kubernetes.ClusterUID || backup.ClusterUID != actual || backup.InstallationID != *installation {
		return errors.New("static seal backup installation or actual cluster mismatch")
	}
	component := p.Components["openbao"]
	if component.Mode != "bundled" {
		return errors.New("restore-seal requires the owned bundled OpenBao")
	}
	_, namespace, _, _, err := parseOpenBaoEndpoint(component.Endpoint)
	if err != nil {
		return err
	}
	run := func(ctx context.Context, command string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, command, args...).Output()
	}
	raw, err := run(ctx, "kubectl", "--context", p.Kubernetes.Context, "get", "namespace", namespace, "-o", "json")
	var ns licenseObject
	if err != nil || json.Unmarshal(raw, &ns) != nil || ns.Metadata.UID != *namespaceUID || ns.Metadata.Labels["ops.platform.io/managed-by"] != "opsctl-bootstrap" || ns.Metadata.Labels["ops.platform.io/installation-id"] != *installation {
		return errors.New("static seal restore namespace identity mismatch")
	}
	if err = provisionAutoUnseal(ctx, p, namespace, run, *backupPath, stderr); err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(map[string]any{"operation": "openbao.restore_seal", "clusterUID": actual, "namespaceUID": *namespaceUID, "installationId": *installation, "keyId": backup.KeyID, "existingBackupRequired": true, "generatedNewKey": false, "businessDataReset": false, "restartPerformed": false})
}
