package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/neatplatform/mint/grace"
	"github.com/neatplatform/mint/health"
	"github.com/neatplatform/mint/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

var (
	// Ensure the client can be managed by grace and checked by health.
	_ grace.Client   = (*ContentClient)(nil)
	_ health.Checker = (*ContentClient)(nil)
)

const defaultRegion = "us-east-1"

var (
	// ErrContentNotFound is returned when the requested file content does not exist.
	ErrContentNotFound = errors.New("file content not found")
)

// ContentConfig holds the settings for connecting to RustFS.
type ContentConfig struct {
	AccessKey string // Access key ID (Required).
	SecretKey string // Secret access key (Required).
	Endpoint  string // URL of the S3 API (Required).
	Region    string // Region to sign requests for (Default: us-east-1).
	Bucket    string // Bucket that holds file contents (Required).
}

func (c ContentConfig) validate() error {
	var errs []error

	if c.AccessKey == "" {
		errs = append(errs, errors.New("AccessKey is required")) //nolint:staticcheck
	}

	if c.SecretKey == "" {
		errs = append(errs, errors.New("SecretKey is required")) //nolint:staticcheck
	}

	if c.Endpoint == "" {
		errs = append(errs, errors.New("Endpoint is required")) //nolint:staticcheck
	}

	if c.Bucket == "" {
		errs = append(errs, errors.New("Bucket is required")) //nolint:staticcheck
	}

	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}

	return nil
}

// ContentClient stores and retrieves file contents in a RustFS bucket through its S3 API.
// It is safe for concurrent use.
type ContentClient struct {
	config      ContentConfig
	newS3Client func(ContentConfig) s3Client

	mu       sync.RWMutex
	s3Client s3Client

	metrics struct {
		opDuration metric.Int64Histogram
	}
}

// s3Client is the subset of s3.Client methods used by this package.
// It allows the S3 client to be mocked in unit tests.
type s3Client interface {
	HeadBucket(context.Context, *s3.HeadBucketInput, ...func(*s3.Options)) (*s3.HeadBucketOutput, error)
	CreateBucket(context.Context, *s3.CreateBucketInput, ...func(*s3.Options)) (*s3.CreateBucketOutput, error)
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
}

// NewContentClient creates a client for storing and retrieving file contents in RustFS.
// It does not contact the server: Connect must be called before the client is used.
func NewContentClient(probe telemetry.Probe, c ContentConfig) (*ContentClient, error) {
	err := c.validate()
	if err != nil {
		return nil, err
	}

	if c.Region == "" {
		c.Region = defaultRegion
	}

	s := &ContentClient{
		config: c,
		newS3Client: func(c ContentConfig) s3Client {
			return s3.New(s3.Options{
				BaseEndpoint:               aws.String(c.Endpoint),
				Region:                     c.Region,
				Credentials:                credentials.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, ""),
				UsePathStyle:               true,
				RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
				ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
			})
		},
	}

	m := probe.Meter()

	s.metrics.opDuration, err = m.Int64Histogram("client_content_operation_duration",
		metric.WithUnit("milliseconds"),
		metric.WithDescription("The duration of content client operations in milliseconds"),
		metric.WithExplicitBucketBoundaries(1, 2, 5, 10, 25, 50, 75, 100, 250, 500, 1000, 5000),
	)

	if err != nil {
		return nil, err
	}

	return s, nil
}

// connected reports whether the client currently holds an S3 client.
func (c *ContentClient) connected() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return c.s3Client != nil
}

// getS3Client returns the current S3 client, or an error if the client is not connected.
func (c *ContentClient) getS3Client() (s3Client, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.s3Client == nil {
		return nil, errors.New("content: Connect must be called first")
	}

	return c.s3Client, nil
}

// observe instruments an operation with a trace span, metrics, and logs.
//
// Call it at the start of the operation, use the returned context for the rest of it,
// and defer the returned function with a pointer to the operation's named error result.
func (c *ContentClient) observe(ctx context.Context, op string) (context.Context, func(err *error)) {
	start := time.Now()

	ctx, span := telemetry.TracerFromContext(ctx).Start(ctx, "content-client."+op,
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
			logger.Error("content client operation failed", "operation", op, "duration_ms", duration, "error", *err)
		} else {
			logger.Debug("content client operation succeeded", "operation", op, "duration_ms", duration)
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

func (c *ContentClient) String() string {
	return "content-client"
}

func (c *ContentClient) Connect(ctx context.Context) (err error) {
	ctx, end := c.observe(ctx, "Connect")
	defer end(&err)

	// Keep the current S3 client if already connected.
	if c.connected() {
		return nil
	}

	if c.newS3Client == nil {
		return errors.New("content: client must be created with NewContentClient")
	}

	// The lock is not held while contacting the server,
	// so other methods fail fast instead of waiting on the network.
	sc := c.newS3Client(c.config)

	if err := c.ensureBucket(ctx, sc); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// Another Connect call may have won the race.
	if c.s3Client == nil {
		c.s3Client = sc
	}

	return nil
}

func (c *ContentClient) ensureBucket(ctx context.Context, sc s3Client) error {
	_, err := sc.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(c.config.Bucket)})
	if err == nil {
		return nil
	}

	if _, ok := errors.AsType[*types.NotFound](err); !ok {
		return fmt.Errorf("cannot connect to rustfs: %w", err)
	}

	in := &s3.CreateBucketInput{
		Bucket: aws.String(c.config.Bucket),
	}

	if c.config.Region != defaultRegion {
		in.CreateBucketConfiguration = &types.CreateBucketConfiguration{
			LocationConstraint: types.BucketLocationConstraint(c.config.Region),
		}
	}

	if _, err := sc.CreateBucket(ctx, in); err != nil {
		return fmt.Errorf("cannot create bucket %s: %w", c.config.Bucket, err)
	}

	return nil
}

func (c *ContentClient) Disconnect(ctx context.Context) (err error) {
	_, end := c.observe(ctx, "Disconnect")
	defer end(&err)

	c.mu.Lock()
	defer c.mu.Unlock()

	c.s3Client = nil

	return nil
}

func (c *ContentClient) CheckHealth(ctx context.Context) error {
	sc, err := c.getS3Client()
	if err != nil {
		return err
	}

	in := &s3.HeadBucketInput{
		Bucket: aws.String(c.config.Bucket),
	}

	if _, err := sc.HeadBucket(ctx, in); err != nil {
		return fmt.Errorf("cannot reach bucket %s: %w", c.config.Bucket, err)
	}

	return nil
}

// Put stores the content of the file with the given UUID, replacing any existing content.
func (c *ContentClient) Put(ctx context.Context, id uuid.UUID, contentType string, content []byte) (err error) {
	ctx, end := c.observe(ctx, "Put")
	defer end(&err)

	sc, err := c.getS3Client()
	if err != nil {
		return err
	}

	in := &s3.PutObjectInput{
		Bucket:        aws.String(c.config.Bucket),
		Key:           aws.String(id.String()),
		Body:          bytes.NewReader(content),
		ContentLength: aws.Int64(int64(len(content))),
		ContentType:   aws.String(contentType),
	}

	if _, err := sc.PutObject(ctx, in); err != nil {
		return fmt.Errorf("cannot put file content %s: %w", id, err)
	}

	return nil
}

// Get returns the content of the file with the given UUID as a stream.
// It returns ErrContentNotFound if the file has no content.
// The caller must close the returned reader.
func (c *ContentClient) Get(ctx context.Context, id uuid.UUID) (_ io.ReadCloser, err error) {
	ctx, end := c.observe(ctx, "Get")
	defer end(&err)

	sc, err := c.getS3Client()
	if err != nil {
		return nil, err
	}

	in := &s3.GetObjectInput{
		Bucket: aws.String(c.config.Bucket),
		Key:    aws.String(id.String()),
	}

	out, err := sc.GetObject(ctx, in)
	if err != nil {
		if _, ok := errors.AsType[*types.NoSuchKey](err); ok {
			err = ErrContentNotFound
		}

		return nil, fmt.Errorf("cannot get file content %s: %w", id, err)
	}

	return out.Body, nil
}
