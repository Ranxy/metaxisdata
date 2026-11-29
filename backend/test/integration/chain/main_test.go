//go:build integration

package chain

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// metadataEnv is the one metadata environment the cross-engine chain scenarios
// share. It starts no source database: each scenario owns its sources and tears
// them down when the test finishes.
var metadataEnv *integrationenv.ServiceEnv

func TestMain(m *testing.M) {
	ctx, cancel := context.WithCancel(context.Background())

	if err := integrationenv.ValidateIntegrationEnv(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "invalid integration service configuration: %v\n", err)
		cancel()
		//nolint:revive // A configuration error must fail the binary.
		os.Exit(1)
	}
	if !integrationenv.ExternalServicesConfigured() && !integrationenv.DockerAvailable(ctx) {
		_, _ = fmt.Println("skipping chain integration tests: docker is unavailable")
		cancel()
		return
	}

	env, cleanup, err := integrationenv.StartMetadataServiceEnv(ctx, "chain")
	if err != nil {
		if errors.Is(err, integrationenv.ErrDockerUnavailable) {
			_, _ = fmt.Println("skipping chain integration tests: docker is unavailable")
			cancel()
			return
		}
		_, _ = fmt.Fprintf(os.Stderr, "failed to start the chain integration environment: %v\n", err)
		cancel()
		//nolint:revive // A failed environment is not a skipped test.
		os.Exit(1)
	}
	metadataEnv = env
	m.Run()
	cleanup()
	integrationenv.CleanupIntegrationServerBinaryCache()
	cancel()
}
