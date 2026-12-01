package app

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/integrations/openbao"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/notification"
	"ops-platform/internal/observability"
)

// notificationEndpointPolicy resolves the delivery egress boundary from the
// environment; an unset list denies every endpoint (fail closed).
func notificationEndpointPolicy() (func(string) bool, error) {
	return notification.AllowedCIDRs(os.Getenv("NOTIFICATION_ALLOWED_CIDRS"))
}

// NewNotificationService builds the admin-facing service for the API process.
// The endpoint sealer uses a dedicated key and the API workload identity.
func NewNotificationService(pool *pgxpool.Pool) (*notification.Service, error) {
	allowed, err := notificationEndpointPolicy()
	if err != nil {
		return nil, errors.New("notification egress ranges are invalid")
	}
	sealer, err := notificationCredentialSealerFromEnv("ops-api")
	if err != nil {
		return nil, err
	}
	return notification.NewService(pool, sealer, allowed)
}

// StartNotificationDispatcher runs the bounded delivery pass on a fixed
// cadence. A failed pass degrades the component and retries on the next tick;
// per-tenant failures never block the other tenants.
func StartNotificationDispatcher(ctx context.Context, pool *pgxpool.Pool, runtime *observability.Runtime) (func(), error) {
	allowed, err := notificationEndpointPolicy()
	if err != nil {
		return nil, errors.New("notification egress ranges are invalid")
	}
	sealer, err := notificationCredentialSealerFromEnv("ops-worker")
	if err != nil {
		return nil, err
	}
	service, err := notification.NewService(pool, sealer, allowed)
	if err != nil {
		return nil, err
	}
	tenants := func(ctx context.Context) ([]uuid.UUID, error) {
		rows, err := pool.Query(ctx, `SELECT tenant_id FROM platform.tenants ORDER BY tenant_id`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var list []uuid.UUID
		for rows.Next() {
			var tenant uuid.UUID
			if err := rows.Scan(&tenant); err != nil {
				return nil, err
			}
			list = append(list, tenant)
		}
		return list, rows.Err()
	}
	run, cancel := context.WithCancel(ctx)
	ticker := time.NewTicker(10 * time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer ticker.Stop()
		for {
			passContext, cancelPass := context.WithTimeout(run, 45*time.Second)
			err := service.RunPass(passContext, tenants)
			cancelPass()
			runtime.Metrics.SetComponentDegraded("notification_dispatch", err != nil && !errors.Is(err, context.Canceled))
			if err != nil && run.Err() == nil {
				runtime.Logger.WarnContext(run, "Notification delivery pass failed; retry scheduled", "failure_code", "notification_dispatch_failed")
			}
			select {
			case <-run.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(cancel); <-done }, nil
}

func notificationCredentialSealerFromEnv(serviceAccount string) (modelconnection.CredentialSealer, error) {
	return dedicatedCredentialSealerFromEnv("OPENBAO_NOTIFICATION_TRANSIT_KEY", serviceAccount)
}

func dedicatedCredentialSealerFromEnv(variable, serviceAccount string) (modelconnection.CredentialSealer, error) {
	key := os.Getenv(variable)
	if key == "" {
		return modelconnection.UnavailableSealer{}, nil
	}
	ca, err := os.ReadFile(os.Getenv("OPENBAO_CA_FILE"))
	if err != nil {
		return nil, errors.New("credential OpenBao CA unavailable")
	}
	client, err := openbao.NewClient(openbao.ClientConfig{Address: os.Getenv("OPENBAO_ADDR"), ServerName: os.Getenv("OPENBAO_SERVER_NAME"), CACertBundle: ca, ServiceDomain: os.Getenv("OPENBAO_SERVICE_DOMAIN")})
	if err != nil {
		return nil, err
	}
	transit, err := openbao.NewProjectedTransit(client, os.Getenv("OPENBAO_PROJECTED_TOKEN_FILE"), serviceAccount)
	if err != nil {
		return nil, err
	}
	protector, err := platformcrypto.NewTransitProtector(transit, key)
	if err != nil {
		return nil, err
	}
	return modelconnection.SealerFromProtector(protector), nil
}
