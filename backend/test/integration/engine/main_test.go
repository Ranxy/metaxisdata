//go:build integration

package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// metadataEnv is the one metadata environment the engine conformance
// scenarios share. It starts no source database: each top-level scenario owns
// its own source and tears it down when the test finishes.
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
		_, _ = fmt.Println("skipping engine integration tests: docker is unavailable")
		cancel()
		return
	}

	env, cleanup, err := integrationenv.StartMetadataServiceEnv(ctx, "engine")
	if err != nil {
		if errors.Is(err, integrationenv.ErrDockerUnavailable) {
			_, _ = fmt.Println("skipping engine integration tests: docker is unavailable")
			cancel()
			return
		}
		_, _ = fmt.Fprintf(os.Stderr, "failed to start the engine integration environment: %v\n", err)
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
