//go:build integration

package client

import (
	"io"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const timeout = 30 * time.Second

func getenv(key, val string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}

	return val
}

// readAll reads and closes r.
func readAll(t *testing.T, r io.ReadCloser) string {
	t.Helper()

	defer func() {
		assert.NoError(t, r.Close())
	}()

	b, err := io.ReadAll(r)
	require.NoError(t, err)

	return string(b)
}
