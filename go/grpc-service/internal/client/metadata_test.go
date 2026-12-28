package client

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/neatplatform/mint/database/pg"
	"github.com/neatplatform/mint/telemetry"
	"go.opentelemetry.io/otel/metric/noop"
	"google.golang.org/protobuf/types/known/timestamppb"

	filev1 "grpc-service/gen/file/v1"
)

func TestNewMetadataClient(t *testing.T) {
	tests := []struct {
		name          string
		probe         telemetry.Probe
		c             pg.Config
		expectedError string
	}{
		{
			name:          "InvalidConfig",
			probe:         telemetry.NewNoopProbe(),
			c:             pg.Config{},
			expectedError: "invalid config: Host is required\nUser is required\nDatabase is required",
		},
		{
			name:  "Success",
			probe: telemetry.NewNoopProbe(),
			c: pg.Config{
				Host:     "localhost",
				User:     "postgres",
				Database: "files",
				SSLMode:  "disable",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewMetadataClient(tc.probe, tc.c)

			if tc.expectedError != "" {
				assert.Nil(t, c)
				assert.EqualError(t, err, tc.expectedError)
				return
			}

			assert.NoError(t, err)
			assert.NotNil(t, c.config)
		})
	}
}

func TestMetadataClient_String(t *testing.T) {
	c := &MetadataClient{}

	assert.Equal(t, "metadata-client", c.String())
}

func TestMetadataClient_Connect(t *testing.T) {
	invalidConfig, _ := pg.Config{Host: "localhost", User: "postgres", Database: "files"}.PoolConfig()
	invalidConfig.MaxConns = 0

	config, _ := pg.Config{Host: "localhost", User: "postgres", Database: "files"}.PoolConfig()

	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name          string
		c             *MetadataClient
		ctx           context.Context
		expectedError string
	}{
		{
			name: "AlreadyConnected",
			c: &MetadataClient{
				pool: &SpyPool{},
			},
			ctx: context.Background(),
		},
		{
			name:          "NotInitialized",
			c:             &MetadataClient{},
			ctx:           context.Background(),
			expectedError: "metadata: client must be created with NewMetadataClient",
		},
		{
			name: "PoolError",
			c: &MetadataClient{
				config: invalidConfig,
			},
			ctx:           context.Background(),
			expectedError: "cannot create connection pool: MaxSize must be >= 1",
		},
		{
			name: "PingError",
			c: &MetadataClient{
				config: config,
			},
			ctx:           canceled,
			expectedError: "cannot connect to database: context canceled",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			err := tc.c.Connect(tc.ctx)

			if tc.expectedError != "" {
				assert.ErrorContains(t, err, tc.expectedError)
				assert.Nil(t, tc.c.pool)
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, tc.c.pool)
			}
		})
	}
}

func TestMetadataClient_Disconnect(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name          string
		c             *MetadataClient
		ctx           context.Context
		expectedError string
	}{
		{
			name: "NotConnected",
			c:    &MetadataClient{},
			ctx:  context.Background(),
		},
		{
			name: "ContextCanceled",
			c: &MetadataClient{
				pool: &SpyPool{},
			},
			ctx:           canceled,
			expectedError: "cannot close connection pool: context canceled",
		},
		{
			name: "Success",
			c: &MetadataClient{
				pool: &SpyPool{},
			},
			ctx: context.Background(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			err := tc.c.Disconnect(tc.ctx)

			assert.Nil(t, tc.c.pool)

			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestMetadataClient_CheckHealth(t *testing.T) {
	tests := []struct {
		name          string
		c             *MetadataClient
		ctx           context.Context
		expectedError string
	}{
		{
			name:          "NotConnected",
			c:             &MetadataClient{},
			ctx:           context.Background(),
			expectedError: "metadata: Connect must be called first",
		},
		{
			name: "PingError",
			c: &MetadataClient{
				pool: &SpyPool{
					PingCalls: []PingCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			ctx:           context.Background(),
			expectedError: "cannot ping database: connection reset by peer",
		},
		{
			name: "Success",
			c: &MetadataClient{
				pool: &SpyPool{
					PingCalls: []PingCall{
						{OutError: nil},
					},
				},
			},
			ctx: context.Background(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			err := tc.c.CheckHealth(tc.ctx)

			if tc.expectedError != "" {
				assert.ErrorContains(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestMetadataClient_Create(t *testing.T) {
	id := uuid.NewV7()
	in := &FileMetadataInput{
		Name:        "README.md",
		ContentType: "text/markdown",
		Size:        4096,
		Checksum:    checksumA,
	}

	tests := []struct {
		name          string
		c             *MetadataClient
		ctx           context.Context
		in            *FileMetadataInput
		expectedModel *filev1.FileMetadata
		expectedError string
	}{
		{
			name:          "NotConnected",
			c:             &MetadataClient{},
			ctx:           context.Background(),
			in:            in,
			expectedError: "metadata: Connect must be called first",
		},
		{
			name: "NoInput",
			c: &MetadataClient{
				pool: &SpyPool{},
			},
			ctx:           context.Background(),
			in:            nil,
			expectedError: "metadata input cannot be nil: invalid input",
		},
		{
			name: "ScanError_AlreadyExists",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{err: &pgconn.PgError{Severity: "ERROR", Code: "23505", Message: "duplicate key value violates unique constraint"}}},
					},
				},
			},
			ctx:           context.Background(),
			in:            in,
			expectedError: "already exists: ERROR: duplicate key value violates unique constraint (SQLSTATE 23505)",
		},
		{
			name: "ScanError_InvalidValues",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{err: &pgconn.PgError{Severity: "ERROR", Code: "23514", Message: "check constraint violated"}}},
					},
				},
			},
			ctx:           context.Background(),
			in:            in,
			expectedError: "invalid input: ERROR: check constraint violated (SQLSTATE 23514)",
		},
		{
			name: "ScanError_ConnectionError",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{err: errors.New("connection reset by peer")}},
					},
				},
			},
			ctx:           context.Background(),
			in:            in,
			expectedError: "connection reset by peer",
		},
		{
			name: "Success",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{values: []any{id, "README.md", "text/markdown", int64(4096), checksumA, createdAt, createdAt}}},
					},
				},
			},
			ctx: context.Background(),
			in:  in,
			expectedModel: &filev1.FileMetadata{
				Uuid:           id.String(),
				Name:           "README.md",
				ContentType:    "text/markdown",
				SizeBytes:      4096,
				ChecksumSha256: checksumA,
				CreatedAt:      timestamppb.New(createdAt),
				UpdatedAt:      timestamppb.New(createdAt),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			m, err := tc.c.Create(tc.ctx, tc.in)

			if tc.expectedError != "" {
				assert.Nil(t, m)
				assert.ErrorContains(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedModel, m)
			}
		})
	}
}

func TestMetadataClient_Get(t *testing.T) {
	id := uuid.NewV7()

	tests := []struct {
		name          string
		c             *MetadataClient
		ctx           context.Context
		uuid          uuid.UUID
		expectedModel *filev1.FileMetadata
		expectedError string
	}{
		{
			name:          "NotConnected",
			c:             &MetadataClient{},
			ctx:           context.Background(),
			uuid:          id,
			expectedError: "metadata: Connect must be called first",
		},
		{
			name: "ScanError_NotFound",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{err: pgx.ErrNoRows}},
					},
				},
			},
			ctx:           context.Background(),
			uuid:          id,
			expectedError: "not found",
		},
		{
			name: "ScanError_ConnectionError",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{err: errors.New("connection reset by peer")}},
					},
				},
			},
			ctx:           context.Background(),
			uuid:          id,
			expectedError: "connection reset by peer",
		},
		{
			name: "Success",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{values: []any{id, "README.md", "text/markdown", int64(4096), checksumA, createdAt, updatedAt}}},
					},
				},
			},
			ctx:  context.Background(),
			uuid: id,
			expectedModel: &filev1.FileMetadata{
				Uuid:           id.String(),
				Name:           "README.md",
				ContentType:    "text/markdown",
				SizeBytes:      4096,
				ChecksumSha256: checksumA,
				CreatedAt:      timestamppb.New(createdAt),
				UpdatedAt:      timestamppb.New(updatedAt),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			m, err := tc.c.Get(tc.ctx, tc.uuid)

			if tc.expectedError != "" {
				assert.Nil(t, m)
				assert.ErrorContains(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedModel, m)
			}
		})
	}
}

func TestMetadataClient_List(t *testing.T) {
	id1 := uuid.NewV7()
	id2 := uuid.NewV7()
	opts := pg.PageOptions{Size: 10}

	tests := []struct {
		name           string
		c              *MetadataClient
		ctx            context.Context
		opts           pg.PageOptions
		expectedModels []*filev1.FileMetadata
		expectedError  string
	}{
		{
			name:          "NotConnected",
			c:             &MetadataClient{},
			ctx:           context.Background(),
			opts:          opts,
			expectedError: "metadata: Connect must be called first",
		},
		{
			name: "QueryError",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryCalls: []QueryCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			ctx:           context.Background(),
			opts:          opts,
			expectedError: "cannot list metadata: connection reset by peer",
		},
		{
			name: "ScanError_ConnectionError",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryCalls: []QueryCall{
						{
							OutRows: &fakeRows{
								values: [][]any{
									{id1, "README.md", "text/markdown", int64(4096), checksumA, createdAt, updatedAt},
								},
								err: errors.New("connection reset by peer"),
							},
						},
					},
				},
			},
			ctx:           context.Background(),
			opts:          opts,
			expectedError: "cannot list metadata: connection reset by peer",
		},
		{
			name: "Success_Empty",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryCalls: []QueryCall{
						{OutRows: &fakeRows{}},
					},
				},
			},
			ctx:            context.Background(),
			opts:           opts,
			expectedModels: []*filev1.FileMetadata{},
		},
		{
			name: "Success",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryCalls: []QueryCall{
						{
							OutRows: &fakeRows{
								values: [][]any{
									{id1, "README.md", "text/markdown", int64(4096), checksumA, createdAt, updatedAt},
									{id2, "icon.png", "image/png", int64(524288), checksumB, createdAt, updatedAt},
								},
							},
						},
					},
				},
			},
			ctx:  context.Background(),
			opts: opts,
			expectedModels: []*filev1.FileMetadata{
				{
					Uuid:           id1.String(),
					Name:           "README.md",
					ContentType:    "text/markdown",
					SizeBytes:      4096,
					ChecksumSha256: checksumA,
					CreatedAt:      timestamppb.New(createdAt),
					UpdatedAt:      timestamppb.New(updatedAt),
				},
				{
					Uuid:           id2.String(),
					Name:           "icon.png",
					ContentType:    "image/png",
					SizeBytes:      524288,
					ChecksumSha256: checksumB,
					CreatedAt:      timestamppb.New(createdAt),
					UpdatedAt:      timestamppb.New(updatedAt),
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			m, err := tc.c.List(tc.ctx, tc.opts)

			if tc.expectedError != "" {
				assert.Nil(t, m)
				assert.ErrorContains(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedModels, m)
			}
		})
	}
}

func TestMetadataClient_Update(t *testing.T) {
	id := uuid.NewV7()
	expectedChecksum := checksumA
	in := &FileMetadataInput{
		Name:        "README.md",
		ContentType: "text/markdown",
		Size:        4096,
		Checksum:    checksumB,
	}

	tests := []struct {
		name             string
		c                *MetadataClient
		ctx              context.Context
		uuid             uuid.UUID
		expectedChecksum string
		in               *FileMetadataInput
		expectedModel    *filev1.FileMetadata
		expectedError    string
	}{
		{
			name:             "NotConnected",
			c:                &MetadataClient{},
			ctx:              context.Background(),
			uuid:             id,
			expectedChecksum: expectedChecksum,
			in:               nil,
			expectedError:    "metadata: Connect must be called first",
		},
		{
			name: "NoInput",
			c: &MetadataClient{
				pool: &SpyPool{},
			},
			ctx:              context.Background(),
			uuid:             id,
			expectedChecksum: expectedChecksum,
			in:               nil,
			expectedError:    "metadata input cannot be nil: invalid input",
		},
		{
			name: "ScanError_NotFoundOrChecksumMismatch",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{err: pgx.ErrNoRows}},
					},
				},
			},
			ctx:              context.Background(),
			uuid:             id,
			expectedChecksum: expectedChecksum,
			in:               in,
			expectedError:    "not found",
		},
		{
			name: "ScanError_InvalidValues",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{err: &pgconn.PgError{Severity: "ERROR", Code: "23514", Message: "check constraint violated"}}},
					},
				},
			},
			ctx:              context.Background(),
			uuid:             id,
			expectedChecksum: expectedChecksum,
			in:               in,
			expectedError:    "invalid input: ERROR: check constraint violated (SQLSTATE 23514)",
		},
		{
			name: "ScanError_ConnectionError",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{err: errors.New("connection reset by peer")}},
					},
				},
			},
			ctx:              context.Background(),
			uuid:             id,
			expectedChecksum: expectedChecksum,
			in:               in,
			expectedError:    "connection reset by peer",
		},
		{
			name: "Success",
			c: &MetadataClient{
				pool: &SpyPool{
					QueryRowCalls: []QueryRowCall{
						{OutRow: &fakeRow{values: []any{id, "README.md", "text/markdown", int64(4096), checksumB, createdAt, updatedAt}}},
					},
				},
			},
			ctx:              context.Background(),
			uuid:             id,
			expectedChecksum: expectedChecksum,
			in:               in,
			expectedModel: &filev1.FileMetadata{
				Uuid:           id.String(),
				Name:           "README.md",
				ContentType:    "text/markdown",
				SizeBytes:      4096,
				ChecksumSha256: checksumB,
				CreatedAt:      timestamppb.New(createdAt),
				UpdatedAt:      timestamppb.New(updatedAt),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			m, err := tc.c.Update(tc.ctx, tc.uuid, tc.expectedChecksum, tc.in)

			if tc.expectedError != "" {
				assert.Nil(t, m)
				assert.ErrorContains(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedModel, m)
			}
		})
	}
}

func TestMetadataClient_Delete(t *testing.T) {
	id := uuid.NewV7()

	tests := []struct {
		name          string
		c             *MetadataClient
		ctx           context.Context
		uuid          uuid.UUID
		expectedError string
	}{
		{
			name:          "NotConnected",
			c:             &MetadataClient{},
			ctx:           context.Background(),
			uuid:          id,
			expectedError: "metadata: Connect must be called first",
		},
		{
			name: "ExecError",
			c: &MetadataClient{
				pool: &SpyPool{
					ExecCalls: []ExecCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			ctx:           context.Background(),
			uuid:          id,
			expectedError: "connection reset by peer",
		},
		{
			name: "NotFound",
			c: &MetadataClient{
				pool: &SpyPool{
					ExecCalls: []ExecCall{
						{OutCommandTag: pgconn.CommandTag{}},
					},
				},
			},
			ctx:           context.Background(),
			uuid:          id,
			expectedError: "not found",
		},
		{
			name: "Success",
			c: &MetadataClient{
				pool: &SpyPool{
					ExecCalls: []ExecCall{
						{OutCommandTag: pgconn.NewCommandTag("DELETE 1")},
					},
				},
			},
			ctx:  context.Background(),
			uuid: id,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			err := tc.c.Delete(tc.ctx, tc.uuid)

			if tc.expectedError != "" {
				assert.ErrorContains(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestScanFileMetadata(t *testing.T) {
	id := uuid.NewV7()
	local := time.FixedZone("UTC-5", -5*60*60)

	tests := []struct {
		name          string
		row           *fakeRow
		expectedModel *filev1.FileMetadata
		expectedError error
	}{
		{
			name:          "ScanError",
			row:           &fakeRow{err: pgx.ErrNoRows},
			expectedError: pgx.ErrNoRows,
		},
		{
			name: "Success",
			row:  &fakeRow{values: []any{id, "a.txt", "text/plain", int64(1024), checksumA, createdAt, updatedAt}},
			expectedModel: &filev1.FileMetadata{
				Uuid:           id.String(),
				Name:           "a.txt",
				ContentType:    "text/plain",
				SizeBytes:      1024,
				ChecksumSha256: checksumA,
				CreatedAt:      timestamppb.New(createdAt),
				UpdatedAt:      timestamppb.New(updatedAt),
			},
		},
		{
			name: "Success_ToUTC",
			row:  &fakeRow{values: []any{id, "a.txt", "text/plain", int64(1024), checksumA, createdAt.In(local), updatedAt.In(local)}},
			expectedModel: &filev1.FileMetadata{
				Uuid:           id.String(),
				Name:           "a.txt",
				ContentType:    "text/plain",
				SizeBytes:      1024,
				ChecksumSha256: checksumA,
				CreatedAt:      timestamppb.New(createdAt),
				UpdatedAt:      timestamppb.New(updatedAt),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, err := scanFileMetadata(tc.row)

			if tc.expectedError != nil {
				assert.Nil(t, m)
				assert.ErrorIs(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedModel, m)
			}
		})
	}
}

func TestMapMetadataError(t *testing.T) {
	tests := []struct {
		name          string
		err           error
		expectedSame  bool
		expectedError error
	}{
		{
			name:          "NoRows",
			err:           pgx.ErrNoRows,
			expectedError: pg.ErrNotFound,
		},
		{
			name:          "WrappedNoRows",
			err:           errors.Join(errors.New("scan"), pgx.ErrNoRows),
			expectedError: pg.ErrNotFound,
		},
		{
			name:          "UniqueViolation",
			err:           &pgconn.PgError{Code: "23505"},
			expectedError: pg.ErrAlreadyExists,
		},
		{
			name:          "NotNullViolation",
			err:           &pgconn.PgError{Code: "23502"},
			expectedError: pg.ErrInvalid,
		},
		{
			name:          "CheckViolation",
			err:           &pgconn.PgError{Code: "23514"},
			expectedError: pg.ErrInvalid,
		},
		{
			name:          "StringDataRightTruncation",
			err:           &pgconn.PgError{Code: "22001"},
			expectedError: pg.ErrInvalid,
		},
		{
			name:          "InvalidTextRepresentation",
			err:           &pgconn.PgError{Code: "22P02"},
			expectedError: pg.ErrInvalid,
		},
		{
			name:         "ContextCanceled",
			err:          context.Canceled,
			expectedSame: true,
		},
		{
			name:         "OtherPgError",
			err:          &pgconn.PgError{Code: "40001"}, // serialization_failure
			expectedSame: true,
		},
		{
			name:         "OtherError",
			err:          errors.New("connection reset by peer"),
			expectedSame: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := mapMetadataError(tc.err)

			if tc.expectedSame {
				assert.Same(t, tc.err, err)
			}

			if tc.expectedError != nil {
				assert.ErrorIs(t, err, tc.expectedError)
				assert.ErrorContains(t, err, "metadata:")

				// Database errors stay in the chain.
				if pe, ok := tc.err.(*pgconn.PgError); ok {
					got, ok := errors.AsType[*pgconn.PgError](err)
					assert.True(t, ok)
					assert.Same(t, pe, got)
				}
			}
		})
	}
}

// -------------------------------------------------- Test Doubles --------------------------------------------------

const (
	checksumA = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	checksumB = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
)

var (
	createdAt = time.Date(2026, time.December, 20, 10, 27, 6, 0, time.UTC)
	updatedAt = time.Date(2026, time.December, 21, 15, 14, 12, 0, time.UTC)
)

// fakeRow implements pgx.Row for testing purposes.
type fakeRow struct {
	values []any
	err    error
}

func (r *fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}

	if len(dest) != len(r.values) {
		return fmt.Errorf("got %d scan destinations for %d values", len(dest), len(r.values))
	}

	for i, v := range r.values {
		reflect.ValueOf(dest[i]).Elem().Set(reflect.ValueOf(v))
	}

	return nil
}

// fakeRows implements pgx.Rows for testing purposes.
type fakeRows struct {
	values  [][]any
	scanErr error // returned by every Scan call
	err     error // returned by Err once the rows are exhausted

	index  int
	closed bool
}

func (r *fakeRows) Close() {
	r.closed = true
}

func (r *fakeRows) Err() error {
	return r.err
}

func (r *fakeRows) CommandTag() pgconn.CommandTag {
	return pgconn.NewCommandTag(fmt.Sprintf("SELECT %d", len(r.values)))
}

func (r *fakeRows) FieldDescriptions() []pgconn.FieldDescription {
	return nil
}

func (r *fakeRows) Next() bool {
	if r.closed || r.index >= len(r.values) {
		r.closed = true
		return false
	}

	r.index++

	return true
}

func (r *fakeRows) Scan(dest ...any) error {
	if r.index == 0 {
		return errors.New("Scan called before Next")
	}

	row := &fakeRow{
		values: r.values[r.index-1],
		err:    r.scanErr,
	}

	return row.Scan(dest...)
}

func (r *fakeRows) Values() ([]any, error) {
	if r.index == 0 {
		return nil, errors.New("Values called before Next")
	}

	return r.values[r.index-1], nil
}

func (r *fakeRows) RawValues() [][]byte {
	return nil
}

func (r *fakeRows) Conn() *pgx.Conn {
	return nil
}

func (r *fakeRows) TypeMap() *pgtype.Map {
	return nil
}

type (
	SpyPool struct {
		PingIndex int
		PingCalls []PingCall

		QueryIndex int
		QueryCalls []QueryCall

		QueryRowIndex int
		QueryRowCalls []QueryRowCall

		ExecIndex int
		ExecCalls []ExecCall
	}

	PingCall struct {
		InCtx    context.Context
		OutError error
	}

	QueryCall struct {
		InCtx    context.Context
		InSQL    string
		InArgs   []any
		OutRows  pgx.Rows
		OutError error
	}

	QueryRowCall struct {
		InCtx  context.Context
		InSQL  string
		InArgs []any
		OutRow pgx.Row
	}

	ExecCall struct {
		InCtx         context.Context
		InSQL         string
		InArgs        []any
		OutCommandTag pgconn.CommandTag
		OutError      error
	}
)

func (s *SpyPool) Close() {
	time.Sleep(100 * time.Millisecond)
}

func (s *SpyPool) Ping(ctx context.Context) error {
	if s.PingIndex >= len(s.PingCalls) {
		panic("Ping called more times than expected")
	}

	i := s.PingIndex
	s.PingIndex++

	s.PingCalls[i].InCtx = ctx

	return s.PingCalls[i].OutError
}

func (s *SpyPool) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if s.QueryIndex >= len(s.QueryCalls) {
		panic("Query called more times than expected")
	}

	i := s.QueryIndex
	s.QueryIndex++

	s.QueryCalls[i].InCtx = ctx
	s.QueryCalls[i].InSQL = sql
	s.QueryCalls[i].InArgs = args

	return s.QueryCalls[i].OutRows, s.QueryCalls[i].OutError
}

func (s *SpyPool) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if s.QueryRowIndex >= len(s.QueryRowCalls) {
		panic("QueryRow called more times than expected")
	}

	i := s.QueryRowIndex
	s.QueryRowIndex++

	s.QueryRowCalls[i].InCtx = ctx
	s.QueryRowCalls[i].InSQL = sql
	s.QueryRowCalls[i].InArgs = args

	return s.QueryRowCalls[i].OutRow
}

func (s *SpyPool) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if s.ExecIndex >= len(s.ExecCalls) {
		panic("Exec called more times than expected")
	}

	i := s.ExecIndex
	s.ExecIndex++

	s.ExecCalls[i].InCtx = ctx
	s.ExecCalls[i].InSQL = sql
	s.ExecCalls[i].InArgs = args

	return s.ExecCalls[i].OutCommandTag, s.ExecCalls[i].OutError
}
