// Package metadata implements persistent storage of file metadata in a PostgreSQL database.
package metadata

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/neatplatform/mint/database/pg"
	"github.com/neatplatform/mint/grace"
	"github.com/neatplatform/mint/health"
	"github.com/neatplatform/mint/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	filemodel "grpc-service-layered/internal/model/file"
)

const (
	// columns must match the order that the scan method expects.
	columns = `id, name, content_type, size_bytes, checksum_sha256, created_at, updated_at`

	createQuery = `
		INSERT INTO metadata (id, name, content_type, size_bytes, checksum_sha256)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING ` + columns

	getQuery = `
		SELECT ` + columns + `
		FROM metadata
		WHERE id = $1`

	listQuery = `
		SELECT ` + columns + `
		FROM metadata
		WHERE id > $1
		ORDER BY id
		LIMIT $2`

	updateQuery = `
		UPDATE metadata
		SET name = $3, content_type = $4, size_bytes = $5, checksum_sha256 = $6, updated_at = now()
		WHERE id = $1 AND checksum_sha256 = $2
		RETURNING ` + columns

	deleteQuery = `
		DELETE FROM metadata
		WHERE id = $1`
)

// Store is the interface for interacting with the data store.
type Store interface {
	grace.Client
	health.Checker

	// Create inserts new file metadata and returns it as stored.
	Create(context.Context, *FileMetadataInput) (*filemodel.FileMetadata, error)

	// Get returns the file metadata with the given UUID.
	Get(context.Context, uuid.UUID) (*filemodel.FileMetadata, error)

	// List returns a page of file metadata.
	List(context.Context, pg.PageOptions) ([]*filemodel.FileMetadata, error)

	// Update replaces the metadata of the file with the given UUID and returns it as stored.
	//
	// The update is applied only if the stored checksum equals the given one,
	// which is the checksum the caller last read.
	// This way, a caller does not unknowingly overwrite the metadata
	// if another client has changed the file's checksum in the meantime.
	//
	// It returns pg.ErrNotFound if the file does not exist or its stored checksum is different.
	Update(context.Context, uuid.UUID, string, *FileMetadataInput) (*filemodel.FileMetadata, error)

	// Delete removes the file metadata with the given UUID.
	Delete(context.Context, uuid.UUID) error
}

// FileMetadataInput contains the fields of FileMetadata that callers can set or update.
type FileMetadataInput struct {
	Name        string
	ContentType string
	Size        int64
	Checksum    string
}

// postgresStore implements Store on top of a PostgreSQL connection pool.
// It is safe for concurrent use, including Connect and Disconnect running alongside other methods.
type postgresStore struct {
	config *pgxpool.Config

	mu   sync.RWMutex
	pool pool

	metrics struct {
		opDuration metric.Int64Histogram
	}
}

// pool is the subset of pgxpool.Pool methods used by this package.
// It allows the connection pool to be mocked in unit tests.
type pool interface {
	Close()
	Ping(context.Context) error
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// New creates a PostgreSQL-backed Store from the given configuration.
// Connect must be called before the store is used.
func New(probe telemetry.Probe, c pg.Config) (Store, error) {
	config, err := c.PoolConfig()
	if err != nil {
		return nil, err
	}

	s := &postgresStore{
		config: config,
	}

	m := probe.Meter()

	s.metrics.opDuration, err = m.Int64Histogram("store_metadata_operation_duration",
		metric.WithUnit("milliseconds"),
		metric.WithDescription("The duration of metadata store operations in milliseconds"),
		metric.WithExplicitBucketBoundaries(1, 2, 5, 10, 25, 50, 75, 100, 250, 500, 1000, 5000),
	)

	if err != nil {
		return nil, err
	}

	return s, nil
}

// connected reports whether the store currently holds an open pool.
func (s *postgresStore) connected() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.pool != nil
}

// getPool returns the current pool, or an error if the store is not connected.
// Callers must use the returned pool for the whole operation rather than reading s.pool again.
func (s *postgresStore) getPool() (pool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.pool == nil {
		return nil, errors.New("metadata: Connect must be called first")
	}

	return s.pool, nil
}

// observe instruments an operation with a trace span, metrics, and logs.
//
// Call it at the start of the operation, use the returned context for the rest of it,
// and defer the returned function with a pointer to the operation's named error result.
func (s *postgresStore) observe(ctx context.Context, op string) (context.Context, func(err *error)) {
	start := time.Now()

	ctx, span := telemetry.TracerFromContext(ctx).Start(ctx, "metadata-store."+op,
		trace.WithSpanKind(trace.SpanKindClient),
	)

	return ctx, func(err *error) {
		defer span.End()

		duration := time.Since(start).Milliseconds()
		logger := telemetry.LoggerFromContext(ctx)

		status := "success"
		if *err != nil {
			status = "error"
			span.RecordError(*err)
			span.SetStatus(codes.Error, (*err).Error())
			logger.Error("metadata store operation failed", "operation", op, "duration_ms", duration, "error", *err)
		} else {
			logger.Debug("metadata store operation succeeded", "operation", op, "duration_ms", duration)
		}

		s.metrics.opDuration.Record(ctx,
			duration,
			metric.WithAttributes(
				attribute.String("operation", op),
				attribute.String("status", status),
			),
		)
	}
}

func (s *postgresStore) String() string {
	return "metadata-store"
}

func (s *postgresStore) Connect(ctx context.Context) (err error) {
	ctx, end := s.observe(ctx, "Connect")
	defer end(&err)

	// Keep the open pool if already connected. Replacing it would leak its connections.
	if s.connected() {
		return nil
	}

	if s.config == nil {
		return errors.New("metadata: store must be created with New")
	}

	// The lock is not held while dialing, so other methods fail fast instead of waiting on the network.
	p, err := pgxpool.NewWithConfig(ctx, s.config)
	if err != nil {
		return fmt.Errorf("cannot create connection pool: %w", err)
	}

	if err := p.Ping(ctx); err != nil {
		p.Close()
		return fmt.Errorf("cannot connect to database: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.pool != nil {
		// Another Connect call won the race.
		p.Close()
	} else {
		s.pool = p
	}

	return nil
}

func (s *postgresStore) Disconnect(ctx context.Context) (err error) {
	ctx, end := s.observe(ctx, "Disconnect")
	defer end(&err)

	// Detach the pool first, so new calls fail immediately with a not-connected error,
	// and a later Connect opens a new pool instead of keeping the one being closed.
	s.mu.Lock()
	p := s.pool
	s.pool = nil
	s.mu.Unlock()

	if p == nil {
		return nil
	}

	// Close blocks until every acquired connection is released.
	// If ctx is done first, the pool keeps closing in the background.
	done := make(chan struct{})
	go func() {
		p.Close()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("cannot close connection pool: %w", ctx.Err())
	}
}

func (s *postgresStore) CheckHealth(ctx context.Context) error {
	p, err := s.getPool()
	if err != nil {
		return err
	}

	if err := p.Ping(ctx); err != nil {
		return fmt.Errorf("cannot ping database: %w", err)
	}

	return nil
}

func (s *postgresStore) Create(ctx context.Context, in *FileMetadataInput) (_ *filemodel.FileMetadata, err error) {
	ctx, end := s.observe(ctx, "Create")
	defer end(&err)

	p, err := s.getPool()
	if err != nil {
		return nil, err
	}

	if in == nil {
		return nil, fmt.Errorf("file metadata input cannot be nil: %w", pg.ErrInvalid)
	}

	id := uuid.NewV7()

	row := p.QueryRow(ctx, createQuery, id, in.Name, in.ContentType, in.Size, in.Checksum)
	created, err := scanFileMetadata(row)
	if err != nil {
		return nil, fmt.Errorf("cannot create file metadata %s: %w", id, mapError(err))
	}

	return created, nil
}

func (s *postgresStore) Get(ctx context.Context, uuid uuid.UUID) (_ *filemodel.FileMetadata, err error) {
	ctx, end := s.observe(ctx, "Get")
	defer end(&err)

	p, err := s.getPool()
	if err != nil {
		return nil, err
	}

	row := p.QueryRow(ctx, getQuery, uuid)
	m, err := scanFileMetadata(row)
	if err != nil {
		return nil, fmt.Errorf("cannot get file metadata %s: %w", uuid, mapError(err))
	}

	return m, nil
}

func (s *postgresStore) List(ctx context.Context, opts pg.PageOptions) (_ []*filemodel.FileMetadata, err error) {
	ctx, end := s.observe(ctx, "List")
	defer end(&err)

	p, err := s.getPool()
	if err != nil {
		return nil, err
	}

	opts = opts.Normalize()

	rows, err := p.Query(ctx, listQuery, opts.After, opts.Size)
	if err != nil {
		return nil, fmt.Errorf("cannot list metadata: %w", mapError(err))
	}

	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*filemodel.FileMetadata, error) {
		return scanFileMetadata(row)
	})

	if err != nil {
		return nil, fmt.Errorf("cannot list metadata: %w", mapError(err))
	}

	return list, nil
}

func (s *postgresStore) Update(ctx context.Context, uuid uuid.UUID, expectedChecksum string, in *FileMetadataInput) (_ *filemodel.FileMetadata, err error) {
	ctx, end := s.observe(ctx, "Update")
	defer end(&err)

	p, err := s.getPool()
	if err != nil {
		return nil, err
	}

	if in == nil {
		return nil, fmt.Errorf("file metadata input cannot be nil: %w", pg.ErrInvalid)
	}

	row := p.QueryRow(ctx, updateQuery, uuid, expectedChecksum, in.Name, in.ContentType, in.Size, in.Checksum)
	updated, err := scanFileMetadata(row)
	if err != nil {
		return nil, fmt.Errorf("cannot update file metadata %s with checksum %s: %w", uuid, expectedChecksum, mapError(err))
	}

	return updated, nil
}

func (s *postgresStore) Delete(ctx context.Context, uuid uuid.UUID) (err error) {
	ctx, end := s.observe(ctx, "Delete")
	defer end(&err)

	p, err := s.getPool()
	if err != nil {
		return err
	}

	tag, err := p.Exec(ctx, deleteQuery, uuid)
	if err != nil {
		return fmt.Errorf("cannot delete file metadata %s: %w", uuid, mapError(err))
	}

	if tag.RowsAffected() == 0 {
		return fmt.Errorf("cannot delete file metadata %s: %w", uuid, pg.ErrNotFound)
	}

	return nil
}

// scanFileMetadata reads one row selected with columns.
func scanFileMetadata(row pgx.Row) (*filemodel.FileMetadata, error) {
	var m filemodel.FileMetadata
	if err := row.Scan(&m.UUID, &m.Name, &m.ContentType, &m.Size, &m.Checksum, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}

	// pgx returns timestamptz values in the local time zone.
	m.CreatedAt = m.CreatedAt.UTC()
	m.UpdatedAt = m.UpdatedAt.UTC()

	return &m, nil
}

// mapError converts known pgx and PostgreSQL errors into the sentinel errors.
// It returns any other error unchanged.
func mapError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("metadata: %w", pg.ErrNotFound)
	}

	if pe, ok := errors.AsType[*pgconn.PgError](err); ok {
		// https://www.postgresql.org/docs/current/errcodes-appendix.html
		switch pe.Code {
		case "23505": // unique_violation
			return fmt.Errorf("metadata: %w: %w", pg.ErrAlreadyExists, err)
		case "23502", // not_null_violation
			"23514", // check_violation
			"22001", // string_data_right_truncation
			"22P02": // invalid_text_representation
			return fmt.Errorf("metadata: %w: %w", pg.ErrInvalid, err)
		}
	}

	return err
}
