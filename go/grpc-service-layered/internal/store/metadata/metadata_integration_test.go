//go:build integration

// Integration tests for the PostgreSQL-backed metadata store.
// They run against a real PostgreSQL database with the schema from db/init.
//
// The tests are behind the integration build tag, and their names start with TestIntegration_.
// Run them with:
//
//	make test-integration
//
// The connection settings are read from the following environment variables,
// and default to the values in compose.yaml:
//
//	POSTGRES_HOST      (default: localhost)
//	POSTGRES_PORT      (default: 5432)
//	POSTGRES_USER      (default: postgres)
//	POSTGRES_PASSWORD  (default: postgres)
//	POSTGRES_DATABASE  (default: files)
//
// Tests must be independent of each other: each test creates and cleans up its own state.

package metadata

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neatplatform/mint/database/pg"
	"github.com/neatplatform/mint/telemetry"

	filemodel "grpc-service-layered/internal/model/file"
)

func TestIntegration_PostgresStore_Lifecycle(t *testing.T) {
	config := getIntegrationConfig(t)
	store, err := New(telemetry.NewNoopProbe(), config)
	require.NoError(t, err)

	t.Cleanup(func() {
		// t.Context is canceled before cleanup functions run.
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		assert.NoError(t, store.Disconnect(ctx), "cannot disconnect %s", store)
	})

	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()

	// Not connected yet.
	assert.EqualError(t, store.CheckHealth(ctx), "metadata: Connect must be called first")

	require.NoError(t, store.Connect(ctx), "cannot connect to PostgreSQL")
	assert.NoError(t, store.Connect(ctx), "Connect must be idempotent")
	assert.NoError(t, store.CheckHealth(ctx))

	require.NoError(t, store.Disconnect(ctx))
	assert.NoError(t, store.Disconnect(ctx), "Disconnect must be idempotent")
	assert.EqualError(t, store.CheckHealth(ctx), "metadata: Connect must be called first")

	// The store can be connected again after it is disconnected.
	require.NoError(t, store.Connect(ctx))
	assert.NoError(t, store.CheckHealth(ctx))
	assert.NoError(t, store.Disconnect(ctx))
}

func TestIntegration_PostgresStore_Create(t *testing.T) {
	ctx, store := newIntegrationStore(t)

	t.Run("Success", func(t *testing.T) {
		t.Run("EmptyFile", func(t *testing.T) {
			in := newFileMetadataInput("empty.txt", "text/plain", "")
			m := createFileMetadata(t, ctx, store, in)

			assertMatchesInput(t, in, m)
		})

		t.Run("WithContent", func(t *testing.T) {
			in := newFileMetadataInput("greeting.txt", "text/plain", "Hello, World!")
			m := createFileMetadata(t, ctx, store, in)

			assert.NotEqual(t, uuid.Nil(), m.UUID)

			assertMatchesInput(t, in, m)
			assert.Equal(t, m.CreatedAt, m.UpdatedAt)
			assert.Equal(t, time.UTC, m.CreatedAt.Location())
		})
	})

	t.Run("Invalid", func(t *testing.T) {
		t.Run("NilInput", func(t *testing.T) {
			m, err := store.Create(ctx, nil)

			assert.Nil(t, m)
			assert.ErrorIs(t, err, pg.ErrInvalid)
		})

		tests := []struct {
			name   string
			mutate func(*FileMetadataInput)
		}{
			{"EmptyName", func(in *FileMetadataInput) { in.Name = "" }},
			{"EmptyContentType", func(in *FileMetadataInput) { in.ContentType = "" }},
			{"NegativeSize", func(in *FileMetadataInput) { in.Size = -1 }},
			{"EmptyChecksum", func(in *FileMetadataInput) { in.Checksum = "" }},
			{"ShortChecksum", func(in *FileMetadataInput) { in.Checksum = in.Checksum[:32] }},
			{"UppercaseChecksum", func(in *FileMetadataInput) { in.Checksum = strings.ToUpper(in.Checksum) }},
			{"NonHexChecksum", func(in *FileMetadataInput) { in.Checksum = strings.Repeat("g", 64) }},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				in := newFileMetadataInput("invalid.txt", "text/plain", "Lorem ipsum")
				tc.mutate(in)

				m, err := store.Create(ctx, in)

				assert.Nil(t, m)
				assert.ErrorIs(t, err, pg.ErrInvalid)
			})
		}
	})
}

func TestIntegration_PostgresStore_Get(t *testing.T) {
	ctx, store := newIntegrationStore(t)

	created := createFileMetadata(t, ctx, store,
		newFileMetadataInput("greeting.txt", "test/plain", "Hello, World!"),
	)

	t.Run("Success", func(t *testing.T) {
		m, err := store.Get(ctx, created.UUID)

		require.NoError(t, err)
		assert.Equal(t, m, created)
	})

	t.Run("NotFound", func(t *testing.T) {
		m, err := store.Get(ctx, uuid.NewV7())

		assert.Nil(t, m)
		assert.ErrorIs(t, err, pg.ErrNotFound)
	})
}

func TestIntegration_PostgresStore_List(t *testing.T) {
	ctx, store := newIntegrationStore(t)

	var created []*filemodel.FileMetadata
	for i := range 10 {
		created = append(created, createFileMetadata(t, ctx, store,
			newFileMetadataInput(fmt.Sprintf("list-%d.txt", i), "text/plain", rand.Text()),
		))
	}

	t.Run("AllPages", func(t *testing.T) {
		var (
			found []*filemodel.FileMetadata
			opts  = pg.PageOptions{Size: 2}
		)

		// Other rows, such as the seed data, may be in the table too,
		// so walk every page and pick out the rows this test created.
		for {
			page, err := store.List(ctx, opts)
			require.NoError(t, err)
			require.True(t, len(page) <= opts.Size)

			for _, m := range page {
				if slices.ContainsFunc(created, func(x *filemodel.FileMetadata) bool {
					return x.UUID == m.UUID
				}) {
					found = append(found, m)
				}
			}

			// A page that is not full is the last one.
			if len(page) < opts.Size {
				break
			}

			// The next page starts after the last row (rows are ordered by UUID v7).
			opts.After = page[len(page)-1].UUID
		}

		assert.Equal(t, created, found)
	})

	t.Run("MiddlePage", func(t *testing.T) {
		page, err := store.List(ctx, pg.PageOptions{
			After: created[1].UUID,
			Size:  2,
		})

		require.NoError(t, err)
		require.Len(t, page, 2)

		assert.Equal(t, created[2:4], page)
	})

	t.Run("AfterLastRow", func(t *testing.T) {
		page, err := store.List(ctx, pg.PageOptions{
			After: uuid.Max(),
		})

		require.NoError(t, err)
		assert.Empty(t, page)
	})
}

func TestIntegration_PostgresStore_Update(t *testing.T) {
	ctx, store := newIntegrationStore(t)

	t.Run("Success", func(t *testing.T) {
		created := createFileMetadata(t, ctx, store,
			newFileMetadataInput("README.txt", "test/plain", "First version"),
		)

		in := newFileMetadataInput("README.md", "text/markdown", "Second version")

		updated, err := store.Update(ctx, created.UUID, created.Checksum, in)
		require.NoError(t, err)
		assertMatchesInput(t, in, updated)

		assert.Equal(t, created.UUID, updated.UUID)
		assert.Equal(t, created.CreatedAt, updated.CreatedAt)
		assert.False(t, updated.UpdatedAt.Before(created.UpdatedAt))

		m, err := store.Get(ctx, created.UUID)
		require.NoError(t, err)

		assert.Equal(t, updated, m)
	})

	t.Run("NilInput", func(t *testing.T) {
		created := createFileMetadata(t, ctx, store,
			newFileMetadataInput("README.txt", "test/plain", "First version"),
		)

		updated, err := store.Update(ctx, created.UUID, created.Checksum, nil)
		assert.Nil(t, updated)
		assert.ErrorIs(t, err, pg.ErrInvalid)
	})

	t.Run("NotFound", func(t *testing.T) {
		in := newFileMetadataInput("missing.txt", "test/plain", "")

		updated, err := store.Update(ctx, uuid.NewV7(), in.Checksum, in)
		assert.Nil(t, updated)
		assert.ErrorIs(t, err, pg.ErrNotFound)
	})

	t.Run("InvalidInput", func(t *testing.T) {
		created := createFileMetadata(t, ctx, store,
			newFileMetadataInput("README.txt", "test/plain", "First version"),
		)

		in := newFileMetadataInput("README.md", "text/markdown", "Second version")
		in.Size = -1

		updated, err := store.Update(ctx, created.UUID, created.Checksum, in)
		assert.Nil(t, updated)
		assert.ErrorIs(t, err, pg.ErrInvalid)

		m, err := store.Get(ctx, created.UUID)
		require.NoError(t, err)

		assert.Equal(t, created, m)
	})

	t.Run("StaleChecksum", func(t *testing.T) {
		created := createFileMetadata(t, ctx, store,
			newFileMetadataInput("README.txt", "test/plain", "First version"),
		)

		sum := sha256.Sum256([]byte("stale"))
		checksum := hex.EncodeToString(sum[:])

		in := newFileMetadataInput("README.md", "text/markdown", "Second version")

		updated, err := store.Update(ctx, created.UUID, checksum, in)
		assert.Nil(t, updated)
		assert.ErrorIs(t, err, pg.ErrNotFound)

		m, err := store.Get(ctx, created.UUID)
		require.NoError(t, err)

		assert.Equal(t, created, m)
	})
}

func TestIntegration_PostgresStore_Delete(t *testing.T) {
	ctx, store := newIntegrationStore(t)

	t.Run("Success", func(t *testing.T) {
		created := createFileMetadata(t, ctx, store,
			newFileMetadataInput("greeting.txt", "test/plain", "Hello, World!"),
		)

		err := store.Delete(ctx, created.UUID)
		require.NoError(t, err)

		m, err := store.Get(ctx, created.UUID)
		assert.Nil(t, m)
		assert.ErrorIs(t, err, pg.ErrNotFound)

		err = store.Delete(ctx, created.UUID)
		assert.ErrorIs(t, err, pg.ErrNotFound)
	})

	t.Run("NotFound", func(t *testing.T) {
		err := store.Delete(ctx, uuid.NewV7())
		assert.ErrorIs(t, err, pg.ErrNotFound)
	})
}

// -------------------------------------------------- Test Helpers --------------------------------------------------

const timeout = 30 * time.Second

// newIntegrationStore returns a store connected to the integration database.
// The store is disconnected when the test finishes.
func newIntegrationStore(t *testing.T) (context.Context, Store) {
	t.Helper()

	config := getIntegrationConfig(t)
	store, err := New(telemetry.NewNoopProbe(), config)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	t.Cleanup(cancel)

	err = store.Connect(ctx)
	require.NoError(t, err, "cannot connect to PostgreSQL")

	t.Cleanup(func() {
		// t.Context is canceled before cleanup functions run.
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		assert.NoError(t, store.Disconnect(ctx), "cannot disconnect %s", store)
	})

	return ctx, store
}

// getIntegrationConfig returns the database configuration for the integration tests.
func getIntegrationConfig(t *testing.T) pg.Config {
	t.Helper()

	port, err := strconv.ParseUint(getenv("POSTGRES_PORT", "5432"), 10, 16)
	require.NoError(t, err, "invalid POSTGRES_PORT")

	return pg.Config{
		Host:           getenv("POSTGRES_HOST", "localhost"),
		Port:           uint16(port),
		User:           getenv("POSTGRES_USER", "postgres"),
		Password:       getenv("POSTGRES_PASSWORD", "postgres"),
		Database:       getenv("POSTGRES_DATABASE", "files"),
		SSLMode:        "disable",
		ConnectTimeout: 5 * time.Second,
	}
}

func getenv(key, val string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}

	return val
}

// newFileMetadataInput returns a valid file metadata input whose checksum is derived from content.
func newFileMetadataInput(name, contentType, content string) *FileMetadataInput {
	sum := sha256.Sum256([]byte(content))

	return &FileMetadataInput{
		Name:        name,
		ContentType: contentType,
		Size:        int64(len(content)),
		Checksum:    hex.EncodeToString(sum[:]),
	}
}

// createFileMetadata stores the given file metadata and registers a cleanup that deletes it when the test ends.
func createFileMetadata(t *testing.T, ctx context.Context, store Store, in *FileMetadataInput) *filemodel.FileMetadata {
	t.Helper()

	m, err := store.Create(ctx, in)
	require.NoError(t, err)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		if err := store.Delete(ctx, m.UUID); err != nil {
			assert.ErrorIs(t, err, pg.ErrNotFound)
		}
	})

	return m
}

// assertMatchesInput checks that m holds the fields set by in.
func assertMatchesInput(t *testing.T, in *FileMetadataInput, m *filemodel.FileMetadata) {
	t.Helper()

	assert.Equal(t, in.Name, m.Name)
	assert.Equal(t, in.ContentType, m.ContentType)
	assert.Equal(t, in.Size, m.Size)
	assert.Equal(t, in.Checksum, m.Checksum)
}
