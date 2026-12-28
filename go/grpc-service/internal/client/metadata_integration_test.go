//go:build integration

// Integration tests for the PostgreSQL-backed metadata client.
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

package client

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
	"google.golang.org/protobuf/proto"

	filev1 "grpc-service/gen/file/v1"
)

func TestIntegration_MetadataClient_Lifecycle(t *testing.T) {
	config := getIntegrationPGConfig(t)
	c, err := NewMetadataClient(telemetry.NewNoopProbe(), config)
	require.NoError(t, err)

	t.Cleanup(func() {
		// t.Context is canceled before cleanup functions run.
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		assert.NoError(t, c.Disconnect(ctx), "cannot disconnect %s", c)
	})

	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()

	// Not connected yet.
	assert.EqualError(t, c.CheckHealth(ctx), "metadata: Connect must be called first")

	require.NoError(t, c.Connect(ctx), "cannot connect to PostgreSQL")
	assert.NoError(t, c.Connect(ctx), "Connect must be idempotent")
	assert.NoError(t, c.CheckHealth(ctx))

	require.NoError(t, c.Disconnect(ctx))
	assert.NoError(t, c.Disconnect(ctx), "Disconnect must be idempotent")
	assert.EqualError(t, c.CheckHealth(ctx), "metadata: Connect must be called first")

	// The client can be connected again after it is disconnected.
	require.NoError(t, c.Connect(ctx))
	assert.NoError(t, c.CheckHealth(ctx))
	assert.NoError(t, c.Disconnect(ctx))
}

func TestIntegration_MetadataClient_Create(t *testing.T) {
	ctx, c := newIntegrationMetadataClient(t)

	t.Run("Success", func(t *testing.T) {
		t.Run("EmptyFile", func(t *testing.T) {
			in := newFileMetadataInput("empty.txt", "text/plain", "")
			m := createFileMetadata(t, ctx, c, in)

			assertMatchesInput(t, in, m)
		})

		t.Run("WithContent", func(t *testing.T) {
			in := newFileMetadataInput("greeting.txt", "text/plain", "Hello, World!")
			m := createFileMetadata(t, ctx, c, in)

			id, err := uuid.Parse(m.Uuid)
			assert.NoError(t, err)
			assert.NotEqual(t, uuid.Nil(), id)

			assertMatchesInput(t, in, m)
			assertProtoEqual(t, m.CreatedAt, m.UpdatedAt)
		})
	})

	t.Run("Invalid", func(t *testing.T) {
		t.Run("NilInput", func(t *testing.T) {
			m, err := c.Create(ctx, nil)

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

				m, err := c.Create(ctx, in)

				assert.Nil(t, m)
				assert.ErrorIs(t, err, pg.ErrInvalid)
			})
		}
	})
}

func TestIntegration_MetadataClient_Get(t *testing.T) {
	ctx, c := newIntegrationMetadataClient(t)

	created := createFileMetadata(t, ctx, c,
		newFileMetadataInput("greeting.txt", "test/plain", "Hello, World!"),
	)

	t.Run("Success", func(t *testing.T) {
		id, err := uuid.Parse(created.Uuid)
		assert.NoError(t, err)

		m, err := c.Get(ctx, id)
		require.NoError(t, err)

		assertProtoEqual(t, created, m)
	})

	t.Run("NotFound", func(t *testing.T) {
		m, err := c.Get(ctx, uuid.NewV7())
		assert.Nil(t, m)
		assert.ErrorIs(t, err, pg.ErrNotFound)
	})
}

func TestIntegration_MetadataClient_List(t *testing.T) {
	ctx, c := newIntegrationMetadataClient(t)

	var created []*filev1.FileMetadata
	for i := range 10 {
		created = append(created, createFileMetadata(t, ctx, c,
			newFileMetadataInput(fmt.Sprintf("list-%d.txt", i), "text/plain", rand.Text()),
		))
	}

	t.Run("AllPages", func(t *testing.T) {
		var (
			found []*filev1.FileMetadata
			opts  = pg.PageOptions{Size: 2}
		)

		// Other rows, such as the seed data, may be in the table too,
		// so walk every page and pick out the rows this test created.
		for {
			page, err := c.List(ctx, opts)
			require.NoError(t, err)
			require.True(t, len(page) <= opts.Size)

			for _, m := range page {
				if slices.ContainsFunc(created, func(x *filev1.FileMetadata) bool {
					return x.Uuid == m.Uuid
				}) {
					found = append(found, m)
				}
			}

			// A page that is not full is the last one.
			if len(page) < opts.Size {
				break
			}

			after, err := uuid.Parse(page[len(page)-1].Uuid)
			assert.NoError(t, err)

			// The next page starts after the last row (rows are ordered by UUID v7).
			opts.After = after
		}

		assertProtoSliceEqual(t, created, found)
	})

	t.Run("MiddlePage", func(t *testing.T) {
		after, err := uuid.Parse(created[1].Uuid)
		assert.NoError(t, err)

		page, err := c.List(ctx, pg.PageOptions{
			After: after,
			Size:  2,
		})

		require.NoError(t, err)
		require.Len(t, page, 2)

		assertProtoSliceEqual(t, created[2:4], page)
	})

	t.Run("AfterLastRow", func(t *testing.T) {
		page, err := c.List(ctx, pg.PageOptions{
			After: uuid.Max(),
		})

		require.NoError(t, err)
		assert.Empty(t, page)
	})
}

func TestIntegration_MetadataClient_Update(t *testing.T) {
	ctx, c := newIntegrationMetadataClient(t)

	t.Run("Success", func(t *testing.T) {
		created := createFileMetadata(t, ctx, c,
			newFileMetadataInput("README.txt", "test/plain", "First version"),
		)

		in := newFileMetadataInput("README.md", "text/markdown", "Second version")

		id, err := uuid.Parse(created.Uuid)
		assert.NoError(t, err)

		updated, err := c.Update(ctx, id, created.ChecksumSha256, in)
		require.NoError(t, err)
		assertMatchesInput(t, in, updated)

		assert.Equal(t, created.Uuid, updated.Uuid)
		assertProtoEqual(t, created.CreatedAt, updated.CreatedAt)
		assert.False(t, updated.UpdatedAt.AsTime().Before(created.UpdatedAt.AsTime()))

		m, err := c.Get(ctx, id)
		require.NoError(t, err)

		assertProtoEqual(t, updated, m)
	})

	t.Run("NilInput", func(t *testing.T) {
		created := createFileMetadata(t, ctx, c,
			newFileMetadataInput("README.txt", "test/plain", "First version"),
		)

		id, err := uuid.Parse(created.Uuid)
		assert.NoError(t, err)

		updated, err := c.Update(ctx, id, created.ChecksumSha256, nil)
		assert.Nil(t, updated)
		assert.ErrorIs(t, err, pg.ErrInvalid)
	})

	t.Run("NotFound", func(t *testing.T) {
		in := newFileMetadataInput("missing.txt", "test/plain", "")

		updated, err := c.Update(ctx, uuid.NewV7(), in.Checksum, in)
		assert.Nil(t, updated)
		assert.ErrorIs(t, err, pg.ErrNotFound)
	})

	t.Run("InvalidInput", func(t *testing.T) {
		created := createFileMetadata(t, ctx, c,
			newFileMetadataInput("README.txt", "test/plain", "First version"),
		)

		in := newFileMetadataInput("README.md", "text/markdown", "Second version")
		in.Size = -1

		id, err := uuid.Parse(created.Uuid)
		assert.NoError(t, err)

		updated, err := c.Update(ctx, id, created.ChecksumSha256, in)
		assert.Nil(t, updated)
		assert.ErrorIs(t, err, pg.ErrInvalid)

		m, err := c.Get(ctx, id)
		require.NoError(t, err)

		assertProtoEqual(t, created, m)
	})

	t.Run("StaleChecksum", func(t *testing.T) {
		created := createFileMetadata(t, ctx, c,
			newFileMetadataInput("README.txt", "test/plain", "First version"),
		)

		sum := sha256.Sum256([]byte("stale"))
		checksum := hex.EncodeToString(sum[:])

		in := newFileMetadataInput("README.md", "text/markdown", "Second version")

		id, err := uuid.Parse(created.Uuid)
		assert.NoError(t, err)

		updated, err := c.Update(ctx, id, checksum, in)
		assert.Nil(t, updated)
		assert.ErrorIs(t, err, pg.ErrNotFound)

		m, err := c.Get(ctx, id)
		require.NoError(t, err)

		assertProtoEqual(t, created, m)
	})
}

func TestIntegration_MetadataClient_Delete(t *testing.T) {
	ctx, c := newIntegrationMetadataClient(t)

	t.Run("Success", func(t *testing.T) {
		created := createFileMetadata(t, ctx, c,
			newFileMetadataInput("greeting.txt", "test/plain", "Hello, World!"),
		)

		id, err := uuid.Parse(created.Uuid)
		assert.NoError(t, err)

		err = c.Delete(ctx, id)
		require.NoError(t, err)

		m, err := c.Get(ctx, id)
		assert.Nil(t, m)
		assert.ErrorIs(t, err, pg.ErrNotFound)

		err = c.Delete(ctx, id)
		assert.ErrorIs(t, err, pg.ErrNotFound)
	})

	t.Run("NotFound", func(t *testing.T) {
		err := c.Delete(ctx, uuid.NewV7())
		assert.ErrorIs(t, err, pg.ErrNotFound)
	})
}

// -------------------------------------------------- Test Helpers --------------------------------------------------

// newIntegrationMetadataClient returns a client connected to the integration database.
// The client is disconnected when the test finishes.
func newIntegrationMetadataClient(t *testing.T) (context.Context, *MetadataClient) {
	t.Helper()

	config := getIntegrationPGConfig(t)
	c, err := NewMetadataClient(telemetry.NewNoopProbe(), config)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	t.Cleanup(cancel)

	err = c.Connect(ctx)
	require.NoError(t, err, "cannot connect to PostgreSQL")

	t.Cleanup(func() {
		// t.Context is canceled before cleanup functions run.
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		assert.NoError(t, c.Disconnect(ctx), "cannot disconnect %s", c)
	})

	return ctx, c
}

// getIntegrationPGConfig returns the database configuration for the integration tests.
func getIntegrationPGConfig(t *testing.T) pg.Config {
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
func createFileMetadata(t *testing.T, ctx context.Context, c *MetadataClient, in *FileMetadataInput) *filev1.FileMetadata {
	t.Helper()

	m, err := c.Create(ctx, in)
	require.NoError(t, err)

	id, err := uuid.Parse(m.Uuid)
	require.NoError(t, err)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		if err := c.Delete(ctx, id); err != nil {
			assert.ErrorIs(t, err, pg.ErrNotFound)
		}
	})

	return m
}

// assertMatchesInput checks that m holds the fields set by in.
func assertMatchesInput(t *testing.T, in *FileMetadataInput, m *filev1.FileMetadata) {
	t.Helper()

	assert.Equal(t, in.Name, m.Name)
	assert.Equal(t, in.ContentType, m.ContentType)
	assert.Equal(t, in.Size, m.SizeBytes)
	assert.Equal(t, in.Checksum, m.ChecksumSha256)
}

// assertProtoEqual checks that two protobuf messages are equal.
func assertProtoEqual(t *testing.T, expected, actual proto.Message) bool {
	t.Helper()

	return assert.Truef(t, proto.Equal(expected, actual),
		"protobuf messages are not equal:\nexpected: %v\nactual:   %v", expected, actual,
	)
}

// assertProtoSliceEqual checks that two slices of protobuf messages are equal, element by element and in order.
func assertProtoSliceEqual[M proto.Message](t *testing.T, expected, actual []M) bool {
	t.Helper()

	equal := slices.EqualFunc(expected, actual, func(a, b M) bool {
		return proto.Equal(a, b)
	})

	return assert.Truef(t, equal,
		"protobuf messages are not equal:\nexpected: %v\nactual:   %v", expected, actual,
	)
}
