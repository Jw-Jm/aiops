package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ops-platform/internal/bundle"
	"ops-platform/internal/bundle/drivers"
	"ops-platform/internal/profile"
	"ops-platform/internal/sealrecovery"
)

func runOffline(ctx context.Context, args []string, install bool, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("opsctl offline", flag.ContinueOnError)
	flags.SetOutput(stderr)
	selected := flags.String("profile", "", "resolved Profile path for import, or core for install")
	resolvedPath := flags.String("resolved", "", "resolved Profile path for install")
	bundlePath := flags.String("bundle", "", "local verified Bundle directory")
	keyPath := flags.String("key", "", "independently trusted public key outside Bundle")
	businessPath := flags.String("business-values", "", "explicit installation-business-values/v1 operator input for SP04–SP06")
	foundationOnly := flags.Bool("foundation-only", false, "explicit historical foundation deployment; does not deliver SP04–SP06")
	initializeCommands := flags.Bool("initialize-commands", false, "explicit first SP07 initialization during business activation after native PKI/SSH bootstrap")
	stage := flags.String("stage", "", "current initialization phase: dependencies, bootstrap-api or business")
	autoUnsealBackup := flags.String("auto-unseal-backup", "", "repository-external private 0600 backup for the generated OpenBao static auto-unseal key (required for --stage dependencies)")
	tokenPath := flags.String("registration-token-file", "", "repository-external private session token (native) or operator bearer (legacy) for source binding verification")
	offline := flags.Bool("offline", false, "require offline installation")
	nodeName := flags.String("node-name", "", "containerd import-only: explicit local Kubernetes node name")
	nodeUID := flags.String("node-uid", "", "containerd import-only: independently observed node UID")
	socket := flags.String("containerd-address", "", "containerd import-only: absolute local Unix socket")
	snapshotter := flags.String("snapshotter", "", "containerd import-only: explicit CRI snapshotter")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *bundlePath == "" || *keyPath == "" || *selected == "" {
		return errors.New("requires --profile, --bundle, --key")
	}
	if *initializeCommands && (!install || *foundationOnly || *stage != "business") {
		return errors.New("--initialize-commands requires current --stage business")
	}
	var business bundle.BusinessValues
	if install {
		if (*businessPath == "") == (!*foundationOnly) {
			return errors.New("current install requires --business-values; historical foundation requires explicit --foundation-only (mutually exclusive)")
		}
		if !*foundationOnly && *stage != "dependencies" && *stage != "bootstrap-api" && *stage != "business" {
			return errors.New("current install requires explicit --stage dependencies, bootstrap-api or business")
		}
		if *foundationOnly && *stage != "" {
			return errors.New("stages require current business values")
		}
		if !*foundationOnly && *stage == "dependencies" && *autoUnsealBackup == "" {
			return errors.New("dependencies stage requires --auto-unseal-backup <private path> for the static auto-unseal key backup")
		}
		if *autoUnsealBackup != "" && (*foundationOnly || *stage != "dependencies") {
			return errors.New("--auto-unseal-backup is only valid for current --stage dependencies")
		}
		if *autoUnsealBackup != "" && !outsideGitTree(filepath.Dir(*autoUnsealBackup)) {
			return errors.New("the auto-unseal key backup must remain outside every Git checkout")
		}
		if *autoUnsealBackup != "" {
			if _, err := os.Lstat(*autoUnsealBackup); err == nil && !outsideGitTree(*autoUnsealBackup) {
				return errors.New("the auto-unseal key backup must remain outside every Git checkout")
			} else if err != nil && !os.IsNotExist(err) {
				return errors.New("auto-unseal key backup path is unavailable")
			}
		}
		if *businessPath != "" {
			f, err := os.Open(*businessPath)
			if err != nil {
				return errors.New("business values file unavailable")
			}
			business, err = bundle.ReadBusinessValues(f)
			closeErr := f.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
		}
	} else if *businessPath != "" || *foundationOnly || *stage != "" {
		return errors.New("business values and foundation-only are install-only options")
	}
	if *tokenPath != "" && (!install || *foundationOnly || *stage != "business") {
		return errors.New("registration token is only valid for current business activation")
	}
	if install && !*foundationOnly && *stage == "business" && *tokenPath == "" {
		return errors.New("business activation requires --registration-token-file for actual API registrations")
	}
	profilePath := *selected
	if install {
		if *selected != "core" || *resolvedPath == "" || !*offline {
			return errors.New("usage: opsctl install --profile core --resolved <file> --bundle <dir> --key <pubkey> --offline")
		}
		profilePath = *resolvedPath
	} else if *resolvedPath != "" {
		return errors.New("--resolved is only used by install")
	}
	p, err := readResolvedProfile(profilePath)
	if err != nil {
		return err
	}
	if err := ensureTrustKeyIsExternal(*bundlePath, *keyPath); err != nil {
		return err
	}
	raw, err := readBoundedFile(filepath.Join(*bundlePath, "bundle.lock.json"), maxCLIManifestBytes)
	if err != nil {
		return err
	}
	manifest, err := bundle.ParseManifest(raw)
	if err != nil {
		return err
	}
	signatureText, err := readBoundedFile(filepath.Join(*bundlePath, "bundle.lock.sig"), maxCLISignatureBytes)
	if err != nil {
		return err
	}
	manifest.Signature, err = decodeBase64Signature(signatureText)
	if err != nil {
		return err
	}
	manifest.PayloadPath = filepath.Join(*bundlePath, "payload.tar.zst")
	keyFile, err := os.Open(*keyPath)
	if err != nil {
		return err
	}
	trust, keyErr := bundle.ReadTrustRoot(keyFile)
	closeErr := keyFile.Close()
	if keyErr != nil {
		return keyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if *initializeCommands {
		business, err = business.InitializeCommands()
		if err != nil {
			return err
		}
	}
	var report bundle.ImportReport
	if install && !*foundationOnly && *stage == "business" {
		business, err = verifyInstalledSourceBindings(ctx, p, business, *tokenPath)
		if err != nil {
			return err
		}
	}
	var runtime bundle.RuntimeImporter
	switch p.Runtime.ImageImporter {
	case "orbstack_shared_store":
		if *nodeName != "" || *nodeUID != "" || *socket != "" || *snapshotter != "" {
			return errors.New("containerd node options cannot target OrbStack shared store")
		}
		runtime = drivers.OrbStackSharedStore{}
	case "containerd_ctr":
		if install {
			if *nodeName != "" || *nodeUID != "" || *socket != "" || *snapshotter != "" {
				return errors.New("install verifies all preloaded nodes; node socket options are import-only")
			}
			runtime = &drivers.PreloadedContainerd{}
		} else {
			if *nodeName == "" || *nodeUID == "" || *socket == "" || *snapshotter == "" {
				return errors.New("containerd import requires --node-name --node-uid --containerd-address --snapshotter; run locally on every node")
			}
			runtime = &drivers.LocalContainerd{Address: *socket, NodeName: *nodeName, NodeUID: *nodeUID, Snapshotter: *snapshotter}
		}
	default:
		return errors.New("CAPABILITY_DISABLED: unresolved or unsupported image importer")
	}
	if install {
		if !*foundationOnly && *stage == "dependencies" {
			if err := provisionAutoUnseal(ctx, p, drivers.Run, *autoUnsealBackup, stderr); err != nil {
				return err
			}
		}
		if *foundationOnly {
			report, err = bundle.Install(ctx, manifest, trust, p, runtime, drivers.Run)
		} else {
			report, err = bundle.InstallCurrent(ctx, manifest, trust, p, runtime, drivers.Run, business, *stage)
		}
	} else {
		report, err = bundle.Import(ctx, manifest, trust, p, runtime)
	}
	if err != nil {
		return err
	}
	if err := json.NewEncoder(stdout).Encode(report); err != nil {
		return fmt.Errorf("write import report: %w", err)
	}
	return nil
}

// provisionAutoUnseal generates this installation's static auto-unseal key,
// stores it as the ops-openbao-auto-unseal Secret attributed to the current
// installation id, and writes the repository-external private backup. Re-runs
// refuse: the previous installation's Secret and backup must be retired
// explicitly by the reset path first (plan S02, §4.4).
func provisionAutoUnseal(ctx context.Context, p profile.ResolvedProfile, run bundle.CommandRunner, backupPath string, stderr io.Writer) error {
	const namespace = "ops-system"
	if _, err := run(ctx, "kubectl", "--context", p.Kubernetes.Context, "-n", namespace, "get", "secret", "ops-openbao-auto-unseal"); err == nil {
		return errors.New("AUTO_UNSEAL_SECRET_EXISTS: ops-openbao-auto-unseal already exists; retire the previous installation's Secret and backup before generating a new key")
	}
	key, keyID, err := sealrecovery.Generate()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "ops-auto-unseal-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	keyFile := filepath.Join(dir, "unseal.key")
	if err := os.WriteFile(keyFile, key, 0o600); err != nil {
		return err
	}
	if _, err := run(ctx, "kubectl", "--context", p.Kubernetes.Context, "-n", namespace, "create", "secret", "generic", "ops-openbao-auto-unseal", "--from-file=unseal.key="+keyFile, "--from-literal=keyId="+keyID); err != nil {
		return errors.New("AUTO_UNSEAL_SECRET_CREATE_FAILED: the Secret was not created; no key material was persisted")
	}
	installation, err := run(ctx, "kubectl", "--context", p.Kubernetes.Context, "get", "namespace", namespace, "-o", `jsonpath={.metadata.labels.ops\.platform\.io/installation-id}`)
	if err != nil || strings.TrimSpace(string(installation)) == "" {
		return errors.New("AUTO_UNSEAL_INSTALLATION_UNRESOLVED: the namespace installation id label is required to attribute the auto-unseal Secret")
	}
	if _, err := run(ctx, "kubectl", "--context", p.Kubernetes.Context, "-n", namespace, "label", "secret", "ops-openbao-auto-unseal", "ops.platform.io/installation-id="+strings.TrimSpace(string(installation))); err != nil {
		return errors.New("AUTO_UNSEAL_SECRET_ATTRIBUTION_FAILED: attribute the Secret by installation id before continuing")
	}
	backup := sealrecovery.RecoveryFile{
		SchemaVersion:  sealrecovery.SchemaVersion,
		ClusterUID:     p.Kubernetes.ClusterUID,
		InstallationID: strings.TrimSpace(string(installation)),
		KeyID:          keyID,
		Key:            base64.StdEncoding.EncodeToString(key),
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
		Note:           "installer-generated OpenBao static auto-unseal key; retire together with the installation Secret on clean reinstall",
	}
	if err := sealrecovery.WriteBackup(backupPath, backup); err != nil {
		// The Secret now exists without its private backup: stop loudly instead
		// of leaving key material unaccounted for.
		return fmt.Errorf("AUTO_UNSEAL_BACKUP_WRITE_FAILED: %w; retire the just-created Secret before retrying", err)
	}
	fmt.Fprintf(stderr, "auto-unseal Secret ops-openbao-auto-unseal created (key id %s); private backup at %s\n", keyID, backupPath)
	return nil
}
