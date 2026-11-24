package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os/exec"
	"time"

	"ops-platform/internal/bootstrap"
)

func inspectEnvironment(ctx context.Context, contextName, namespace string) (bootstrap.EnvironmentCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return bootstrap.InspectEnvironment(ctx, contextName, namespace, func(ctx context.Context, command string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, command, args...).Output()
	})
}

func runEnvironmentReset(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	f := flag.NewFlagSet("opsctl environment reset", flag.ContinueOnError)
	f.SetOutput(stderr)
	contextName := f.String("context", "", "explicit Kubernetes context")
	namespace := f.String("namespace", "", "dedicated installation namespace")
	uid := f.String("previous-namespace-uid", "", "exact previous namespace UID")
	id := f.String("previous-installation-id", "", "exact previous installation ID")
	execute := f.Bool("execute", false, "destroy identified installation and local data; default prints plan only")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected reset arguments")
	}
	run := func(ctx context.Context, command string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, command, args...).Output()
	}
	var report bootstrap.EnvironmentReset
	var err error
	if *execute {
		report, err = bootstrap.ResetEnvironment(ctx, *contextName, *namespace, *uid, *id, run)
	} else {
		report, err = bootstrap.PlanEnvironmentReset(ctx, *contextName, *namespace, *uid, *id, run)
	}
	if outputErr := json.NewEncoder(stdout).Encode(report); outputErr != nil {
		return outputErr
	}
	return err
}

func runEnvironmentCheck(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	f := flag.NewFlagSet("opsctl environment check", flag.ContinueOnError)
	f.SetOutput(stderr)
	contextName := f.String("context", "", "explicit Kubernetes context")
	namespace := f.String("namespace", "", "target installation namespace")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *contextName == "" || *namespace == "" {
		return errors.New("environment check requires --context and --namespace")
	}
	report, err := inspectEnvironment(ctx, *contextName, *namespace)
	if outputErr := json.NewEncoder(stdout).Encode(report); outputErr != nil {
		return outputErr
	}
	if err != nil {
		return err
	}
	if report.State != "CLEAN" {
		return errors.New("ENVIRONMENT_RESIDUAL: target is not a new environment; inspect findings before initialization")
	}
	return nil
}
