//go:build integration

// Integration tests for the RustFS-backed content client.
// They run against a real RustFS server through its S3 API.
//
// The tests are behind the integration build tag, and their names start with TestIntegration_.
// Run them with:
//
//	make test-integration
//
// The connection settings are read from the following environment variables,
// and default to the values in compose.yaml:
//
//	RUSTFS_ENDPOINT    (default: http://localhost:9000)
//	RUSTFS_ACCESS_KEY  (default: rustfsadmin)
//	RUSTFS_SECRET_KEY  (default: rustfsadmin)
//	RUSTFS_REGION      (default: ca-central-1)
//
// Tests must be independent of each other: each test creates and cleans up its own state.

package client

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/neatplatform/mint/telemetry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

func TestIntegration_ContentClient_Lifecycle(t *testing.T) {
	config := getIntegrationContentConfig()
	cleanupBucket(t, config.Bucket)

	c, err := NewContentClient(telemetry.NewNoopProbe(), config)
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
	assert.EqualError(t, c.CheckHealth(ctx), "content: Connect must be called first")

	require.NoError(t, c.Connect(ctx), "cannot connect to RustFS")
	assert.NoError(t, c.Connect(ctx), "Connect must be idempotent")
	assert.NoError(t, c.CheckHealth(ctx))

	require.NoError(t, c.Disconnect(ctx))
	assert.NoError(t, c.Disconnect(ctx), "Disconnect must be idempotent")
	assert.EqualError(t, c.CheckHealth(ctx), "content: Connect must be called first")

	// The client can be connected again after it is disconnected.
	require.NoError(t, c.Connect(ctx))
	assert.NoError(t, c.CheckHealth(ctx))
	assert.NoError(t, c.Disconnect(ctx))
}

func TestIntegration_ContentClient_Connect(t *testing.T) {
	t.Run("InvalidCredentials", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), timeout)
		defer cancel()

		config := getIntegrationContentConfig()
		cleanupBucket(t, config.Bucket)

		config.SecretKey = "invalid-secret-key"

		c, err := NewContentClient(telemetry.NewNoopProbe(), config)
		require.NoError(t, err)

		err = c.Connect(ctx)
		assert.ErrorContains(t, err, "cannot connect to rustfs")

		err = c.CheckHealth(ctx)
		assert.EqualError(t, err, "content: Connect must be called first")
	})
}

func TestIntegration_ContentClient_PutAndGet(t *testing.T) {
	ctx, c := newIntegrationContentClient(t)

	t.Run("NotFound", func(t *testing.T) {
		r, err := c.Get(ctx, uuid.NewV7())

		assert.Nil(t, r)
		assert.ErrorIs(t, err, ErrContentNotFound)
	})

	t.Run("Success_Replace", func(t *testing.T) {
		id := uuid.NewV7()

		require.NoError(t, c.Put(ctx, id, "text/plain", []byte("version 1")))
		require.NoError(t, c.Put(ctx, id, "text/markdown", []byte("# version 2")))

		r, err := c.Get(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, "# version 2", readAll(t, r))
	})

	t.Run("Success_Separate", func(t *testing.T) {
		id1, id2 := uuid.NewV7(), uuid.NewV7()

		require.NoError(t, c.Put(ctx, id1, "text/plain", []byte("first")))
		require.NoError(t, c.Put(ctx, id2, "text/plain", []byte("second")))

		r1, err := c.Get(ctx, id1)
		require.NoError(t, err)
		assert.Equal(t, "first", readAll(t, r1))

		r2, err := c.Get(ctx, id2)
		require.NoError(t, err)
		assert.Equal(t, "second", readAll(t, r2))
	})
}

// -------------------------------------------------- Test Helpers --------------------------------------------------

// newIntegrationContentClient returns a client connected to RustFS, using a new bucket.
// The client is disconnected and the bucket is deleted when the test finishes.
func newIntegrationContentClient(t *testing.T) (context.Context, *ContentClient) {
	t.Helper()

	config := getIntegrationContentConfig()
	cleanupBucket(t, config.Bucket)

	c, err := NewContentClient(telemetry.NewNoopProbe(), config)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	t.Cleanup(cancel)

	err = c.Connect(ctx)
	require.NoError(t, err, "cannot connect to RustFS")

	t.Cleanup(func() {
		// t.Context is canceled before cleanup functions run.
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		assert.NoError(t, c.Disconnect(ctx), "cannot disconnect %s", c)
	})

	return ctx, c
}

// cleanupBucket deletes the bucket and every object in it when the test finishes.
func cleanupBucket(t *testing.T, bucket string) {
	t.Helper()

	config := getIntegrationContentConfig()
	sc := s3.New(s3.Options{
		BaseEndpoint:               aws.String(config.Endpoint),
		Region:                     config.Region,
		Credentials:                credentials.NewStaticCredentialsProvider(config.AccessKey, config.SecretKey, ""),
		UsePathStyle:               true,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})

	t.Cleanup(func() {
		// t.Context is canceled before cleanup functions run.
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		// The bucket does not exist if the test never connected.
		if _, err := sc.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); err != nil {
			if _, ok := errors.AsType[*types.NotFound](err); !ok {
				assert.NoError(t, err, "cannot check bucket %s", bucket)
			}

			return
		}

		// A bucket must be empty before it can be deleted.
		pages := s3.NewListObjectsV2Paginator(sc, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
		for pages.HasMorePages() {
			page, err := pages.NextPage(ctx)
			if !assert.NoError(t, err) {
				return
			}

			for _, obj := range page.Contents {
				_, err := sc.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: obj.Key})
				assert.NoError(t, err)
			}
		}

		_, err := sc.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
		assert.NoError(t, err)
	})
}

// getIntegrationContentConfig returns the client configuration for the integration tests.
// The region is always set, rather than left to the client's default,
// because cleanupBucket creates its own S3 client from this configuration.
func getIntegrationContentConfig() ContentConfig {
	return ContentConfig{
		AccessKey: getenv("RUSTFS_ACCESS_KEY", "rustfsadmin"),
		SecretKey: getenv("RUSTFS_SECRET_KEY", "rustfsadmin"),
		Endpoint:  getenv("RUSTFS_ENDPOINT", "http://localhost:9000"),
		Region:    getenv("RUSTFS_REGION", "ca-central-1"),
		Bucket:    "integration-test-" + uuid.NewV7().String(),
	}
}
