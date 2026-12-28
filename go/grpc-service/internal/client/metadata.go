package client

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
	"google.golang.org/protobuf/types/known/timestamppb"

	filev1 "grpc-service/gen/file/v1"
)

var (
	// Ensure the client can be managed by grace and checked by health.
	_ grace.Client   = (*MetadataClient)(nil)
	_ health.Checker = (*MetadataClient)(nil)
)

const (
	// metadataColumns must match the order that the scan method expects.
	metadataColumns = `id, name, content_type, size_bytes, checksum_sha256, created_at, updated_at`

	metadataCreateQuery = `
		INSERT INTO metadata (id, name, content_type, size_bytes, checksum_sha256)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING ` + metadataColumns

	metadataGetQuery = `
		SELECT ` + metadataColumns + `
		FROM metadata
		WHERE id = $1`

	metadataListQuery = `
		SELECT ` + metadataColumns + `
		FROM metadata
		WHERE id > $1
		ORDER BY id
		LIMIT $2`

	metadataUpdateQuery = `
		UPDATE metadata
		SET name = $3, content_type = $4, size_bytes = $5, checksum_sha256 = $6, updated_at = now()
		WHERE id = $1 AND checksum_sha256 = $2
		RETURNING ` + metadataColumns

	metadataDeleteQuery = `
		DELETE FROM metadata
		WHERE id = $1`
)

// FileMetadataInput contains the fields of FileMetadata that callers can set or update.
type FileMetadataInput struct {
	Name        string
	ContentType string
	Size        int64
	Checksum    string
}

// MetadataClient stores and retrieves file metadata in a PostgreSQL database.
// It is safe for concurrent use, including Connect and Disconnect running alongside other methods.
type MetadataClient struct {
	config *pgxpool.Config

	mu   sync.RWMutex
	pool pgPool

	metrics struct {
		opDuration metric.Int64Histogram
	}
}

// pgPool is the subset of pgxpool.Pool methods used by this package.
// It allows the connection pool to be mocked in unit tests.
type pgPool interface {
	Close()
	Ping(context.Context) error
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// NewMetadataClient creates a new client for storing and retrieving file metadata in a PostgreSQL database.
// Connect must be called before the client is used.
func NewMetadataClient(probe telemetry.Probe, c pg.Config) (*MetadataClient, error) {
	config, err := c.PoolConfig()
	if err != nil {
		return nil, err
	}

	s := &MetadataClient{
		config: config,
	}

	m := probe.Meter()

	s.metrics.opDuration, err = m.Int64Histogram("client_metadata_operation_duration",
		metric.WithUnit("milliseconds"),
		metric.WithDescription("The duration of metadata client operations in milliseconds"),
		metric.WithExplicitBucketBoundaries(1, 2, 5, 10, 25, 50, 75, 100, 250, 500, 1000, 5000),
	)

	if err != nil {
		return nil, err
	}

	return s, nil
}

// connected reports whether the client currently holds an open pool.
func (c *MetadataClient) connected() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return c.pool != nil
}

// getPool returns the current pool, or an error if the client is not connected.
// Callers must use the returned pool for the whole operation rather than reading c.pool again.
func (c *MetadataClient) getPool() (pgPool, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.pool == nil {
		return nil, errors.New("metadata: Connect must be called first")
	}

	return c.pool, nil
}

// observe instruments an operation with a trace span, metrics, and logs.
//
// Call it at the start of the operation, use the returned context for the rest of it,
// and defer the returned function with a pointer to the operation's named error result.
func (c *MetadataClient) observe(ctx context.Context, op string) (context.Context, func(err *error)) {
	start := time.Now()

	ctx, span := telemetry.TracerFromContext(ctx).Start(ctx, "metadata-client."+op,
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
			logger.Error("metadata client operation failed", "operation", op, "duration_ms", duration, "error", *err)
		} else {
			logger.Debug("metadata client operation succeeded", "operation", op, "duration_ms", duration)
		}

		c.metrics.opDuration.Record(ctx,
			duration,
			metric.WithAttributes(
				attribute.String("operation", op),
				attribute.String("status", status),
			),
		)
	}
}

func (c *MetadataClient) String() string {
	return "metadata-client"
}

func (c *MetadataClient) Connect(ctx context.Context) (err error) {
	ctx, end := c.observe(ctx, "Connect")
	defer end(&err)

	// Keep the open pool if already connected. Replacing it would leak its connections.
	if c.connected() {
		return nil
	}

	if c.config == nil {
		return errors.New("metadata: client must be created with NewMetadataClient")
	}

	// The lock is not held while dialing, so other methods fail fast instead of waiting on the network.
	p, err := pgxpool.NewWithConfig(ctx, c.config)
	if err != nil {
		return fmt.Errorf("cannot create connection pool: %w", err)
	}

	if err := p.Ping(ctx); err != nil {
		p.Close()
		return fmt.Errorf("cannot connect to database: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.pool != nil {
		// Another Connect call won the race.
		p.Close()
	} else {
		c.pool = p
	}

	return nil
}

func (c *MetadataClient) Disconnect(ctx context.Context) (err error) {
	ctx, end := c.observe(ctx, "Disconnect")
	defer end(&err)

	// Detach the pool first, so new calls fail immediately with a not-connected error,
	// and a later Connect opens a new pool instead of keeping the one being closed.
	c.mu.Lock()
	p := c.pool
	c.pool = nil
	c.mu.Unlock()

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

func (c *MetadataClient) CheckHealth(ctx context.Context) error {
	p, err := c.getPool()
	if err != nil {
		return err
	}

	if err := p.Ping(ctx); err != nil {
		return fmt.Errorf("cannot ping database: %w", err)
	}

	return nil
}

// Create inserts new file metadata and returns it as stored.
func (c *MetadataClient) Create(ctx context.Context, in *FileMetadataInput) (_ *filev1.FileMetadata, err error) {
	ctx, end := c.observe(ctx, "Create")
	defer end(&err)

	p, err := c.getPool()
	if err != nil {
		return nil, err
	}

	if in == nil {
		return nil, fmt.Errorf("file metadata input cannot be nil: %w", pg.ErrInvalid)
	}

	id := uuid.NewV7()

	row := p.QueryRow(ctx, metadataCreateQuery, id, in.Name, in.ContentType, in.Size, in.Checksum)
	created, err := scanFileMetadata(row)
	if err != nil {
		return nil, fmt.Errorf("cannot create file metadata %s: %w", id, mapMetadataError(err))
	}

	return created, nil
}

// Get returns the file metadata with the given UUID.
// It returns pg.ErrNotFound if the file does not exist.
func (c *MetadataClient) Get(ctx context.Context, uuid uuid.UUID) (_ *filev1.FileMetadata, err error) {
	ctx, end := c.observe(ctx, "Get")
	defer end(&err)

	p, err := c.getPool()
	if err != nil {
		return nil, err
	}

	row := p.QueryRow(ctx, metadataGetQuery, uuid)
	m, err := scanFileMetadata(row)
	if err != nil {
		return nil, fmt.Errorf("cannot get file metadata %s: %w", uuid, mapMetadataError(err))
	}

	return m, nil
}

// List returns a page of file metadata.
func (c *MetadataClient) List(ctx context.Context, opts pg.PageOptions) (_ []*filev1.FileMetadata, err error) {
	ctx, end := c.observe(ctx, "List")
	defer end(&err)

	p, err := c.getPool()
	if err != nil {
		return nil, err
	}

	opts = opts.Normalize()

	rows, err := p.Query(ctx, metadataListQuery, opts.After, opts.Size)
	if err != nil {
		return nil, fmt.Errorf("cannot list metadata: %w", mapMetadataError(err))
	}

	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*filev1.FileMetadata, error) {
		return scanFileMetadata(row)
	})

	if err != nil {
		return nil, fmt.Errorf("cannot list metadata: %w", mapMetadataError(err))
	}

	return list, nil
}

// Update replaces the metadata of the file with the given UUID and returns it as stored.
//
// The update is applied only if the stored checksum equals expectedChecksum,
// which is the checksum the caller last read.
// This way, a caller does not unknowingly overwrite the metadata
// if another client has changed the file's checksum in the meantime.
//
// It returns pg.ErrNotFound if the file does not exist or its stored checksum is different.
func (c *MetadataClient) Update(ctx context.Context, uuid uuid.UUID, expectedChecksum string, in *FileMetadataInput) (_ *filev1.FileMetadata, err error) {
	ctx, end := c.observe(ctx, "Update")
	defer end(&err)

	p, err := c.getPool()
	if err != nil {
		return nil, err
	}

	if in == nil {
		return nil, fmt.Errorf("file metadata input cannot be nil: %w", pg.ErrInvalid)
	}

	row := p.QueryRow(ctx, metadataUpdateQuery, uuid, expectedChecksum, in.Name, in.ContentType, in.Size, in.Checksum)
	updated, err := scanFileMetadata(row)
	if err != nil {
		return nil, fmt.Errorf("cannot update file metadata %s with checksum %s: %w", uuid, expectedChecksum, mapMetadataError(err))
	}

	return updated, nil
}

// Delete removes the file metadata with the given UUID.
// It returns pg.ErrNotFound if the file does not exist.
func (c *MetadataClient) Delete(ctx context.Context, uuid uuid.UUID) (err error) {
	ctx, end := c.observe(ctx, "Delete")
	defer end(&err)

	p, err := c.getPool()
	if err != nil {
		return err
	}

	tag, err := p.Exec(ctx, metadataDeleteQuery, uuid)
	if err != nil {
		return fmt.Errorf("cannot delete file metadata %s: %w", uuid, mapMetadataError(err))
	}

	if tag.RowsAffected() == 0 {
		return fmt.Errorf("cannot delete file metadata %s: %w", uuid, pg.ErrNotFound)
	}

	return nil
}

// scanFileMetadata reads one row selected with metadataColumns.
func scanFileMetadata(row pgx.Row) (*filev1.FileMetadata, error) {
	var m filev1.FileMetadata
	var uuid uuid.UUID
	var createdAt, updatedAt time.Time

	if err := row.Scan(&uuid, &m.Name, &m.ContentType, &m.SizeBytes, &m.ChecksumSha256, &createdAt, &updatedAt); err != nil {
		return nil, err
	}

	m.Uuid = uuid.String()
	m.CreatedAt = timestamppb.New(createdAt)
	m.UpdatedAt = timestamppb.New(updatedAt)

	return &m, nil
}

// mapMetadataError converts known pgx and PostgreSQL errors into the sentinel errors.
// It returns any other error unchanged.
func mapMetadataError(err error) error {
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
