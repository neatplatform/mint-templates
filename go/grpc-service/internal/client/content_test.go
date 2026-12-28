package client

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/neatplatform/mint/telemetry"
	"go.opentelemetry.io/otel/metric/noop"
)

func TestContentConfig_validate(t *testing.T) {
	tests := []struct {
		name          string
		config        ContentConfig
		expectedError string
	}{
		{
			name:          "Empty",
			config:        ContentConfig{},
			expectedError: "invalid config: AccessKey is required\nSecretKey is required\nEndpoint is required\nBucket is required",
		},
		{
			name: "MissingAccessKey",
			config: ContentConfig{
				SecretKey: "secret-key",
				Endpoint:  "http://localhost:9000",
				Region:    "us-west-1",
				Bucket:    "files",
			},
			expectedError: "invalid config: AccessKey is required",
		},
		{
			name: "MissingSecretKey",
			config: ContentConfig{
				AccessKey: "access-key",
				Endpoint:  "http://localhost:9000",
				Region:    "us-west-1",
				Bucket:    "files",
			},
			expectedError: "invalid config: SecretKey is required",
		},
		{
			name: "MissingEndpoint",
			config: ContentConfig{
				AccessKey: "access-key",
				SecretKey: "secret-key",
				Region:    "us-west-1",
				Bucket:    "files",
			},
			expectedError: "invalid config: Endpoint is required",
		},
		{
			name: "MissingBucket",
			config: ContentConfig{
				AccessKey: "access-key",
				SecretKey: "secret-key",
				Endpoint:  "http://localhost:9000",
				Region:    "us-west-1",
			},
			expectedError: "invalid config: Bucket is required",
		},
		{
			name: "Success",
			config: ContentConfig{
				AccessKey: "access-key",
				SecretKey: "secret-key",
				Endpoint:  "http://localhost:9000",
				Region:    "us-west-1",
				Bucket:    "files",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.config.validate()

			if tc.expectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestNewContentClient(t *testing.T) {
	tests := []struct {
		name          string
		probe         telemetry.Probe
		c             ContentConfig
		expectedError string
	}{
		{
			name:  "InvalidConfig",
			probe: telemetry.NewNoopProbe(),
			c: ContentConfig{
				AccessKey: "access-key",
				SecretKey: "secret-key",
				Endpoint:  "http://localhost:9000",
			},
			expectedError: "invalid config: Bucket is required",
		},
		{
			name:  "Success_WithDefaultRegion",
			probe: telemetry.NewNoopProbe(),
			c: ContentConfig{
				AccessKey: "access-key",
				SecretKey: "secret-key",
				Endpoint:  "http://localhost:9000",
				Bucket:    "files",
			},
		},
		{
			name:  "Success_WithCustomRegion",
			probe: telemetry.NewNoopProbe(),
			c: ContentConfig{
				AccessKey: "access-key",
				SecretKey: "secret-key",
				Endpoint:  "http://localhost:9000",
				Region:    "us-west-1",
				Bucket:    "files",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewContentClient(tc.probe, tc.c)

			if tc.expectedError != "" {
				assert.Nil(t, c)
				assert.EqualError(t, err, tc.expectedError)
				return
			}

			assert.NoError(t, err)

			assert.NotNil(t, c.config)
			assert.NotNil(t, c.newS3Client)
			assert.NotNil(t, c.newS3Client(c.config))
			assert.Nil(t, c.s3Client)
		})
	}
}

func TestContentClient_String(t *testing.T) {
	c := &ContentClient{}

	assert.Equal(t, "content-client", c.String())
}

func TestContentClient_Connect(t *testing.T) {
	config := ContentConfig{
		AccessKey: "access-key",
		SecretKey: "secret-key",
		Endpoint:  "http://localhost:9000",
		Region:    "us-east-1",
		Bucket:    "files",
	}

	tests := []struct {
		name          string
		c             *ContentClient
		ctx           context.Context
		expectedError string
	}{
		{
			name: "AlreadyConnected",
			c: &ContentClient{
				s3Client: &SpyS3Client{},
			},
			ctx: t.Context(),
		},
		{
			name: "NotCreatedWithNew",
			c: &ContentClient{
				config: config,
			},
			ctx:           t.Context(),
			expectedError: "content: client must be created with NewContentClient",
		},
		{
			name: "HeadBucketFails",
			c: &ContentClient{
				config: config,
				newS3Client: func(ContentConfig) s3Client {
					return &SpyS3Client{
						HeadBucketCalls: []HeadBucketCall{
							{OutError: errors.New("connection refused")},
						},
					}
				},
			},
			ctx:           t.Context(),
			expectedError: "cannot connect to rustfs: connection refused",
		},
		{
			name: "CreateBucketFails",
			c: &ContentClient{
				config: config,
				newS3Client: func(ContentConfig) s3Client {
					return &SpyS3Client{
						HeadBucketCalls: []HeadBucketCall{
							{OutError: &types.NotFound{}},
						},
						CreateBucketCalls: []CreateBucketCall{
							{OutError: errors.New("access denied")},
						},
					}
				},
			},
			ctx:           t.Context(),
			expectedError: "cannot create bucket files: access denied",
		},
		{
			name: "Success_BucketExists",
			c: &ContentClient{
				config: config,
				newS3Client: func(ContentConfig) s3Client {
					return &SpyS3Client{
						HeadBucketCalls: []HeadBucketCall{
							{OutOutput: &s3.HeadBucketOutput{}},
						},
					}
				},
			},
			ctx: t.Context(),
		},
		{
			name: "Success_WithDefaultRegion",
			c: &ContentClient{
				config: config,
				newS3Client: func(ContentConfig) s3Client {
					return &SpyS3Client{
						HeadBucketCalls: []HeadBucketCall{
							{OutError: &types.NotFound{}},
						},
						CreateBucketCalls: []CreateBucketCall{
							{OutOutput: &s3.CreateBucketOutput{}},
						},
					}
				},
			},
			ctx: t.Context(),
		},
		{
			name: "Success_WithCustomRegion",
			c: &ContentClient{
				config: ContentConfig{
					AccessKey: "access-key",
					SecretKey: "secret-key",
					Endpoint:  "http://localhost:9000",
					Region:    "us-west-1",
					Bucket:    "files",
				},
				newS3Client: func(ContentConfig) s3Client {
					return &SpyS3Client{
						HeadBucketCalls: []HeadBucketCall{
							{OutError: &types.NotFound{}},
						},
						CreateBucketCalls: []CreateBucketCall{
							{OutOutput: &s3.CreateBucketOutput{}},
						},
					}
				},
			},
			ctx: t.Context(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			err := tc.c.Connect(tc.ctx)

			if tc.expectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestContentClient_Disconnect(t *testing.T) {
	tests := []struct {
		name string
		c    *ContentClient
		ctx  context.Context
	}{
		{
			name: "Success_NotConnected",
			c:    &ContentClient{},
			ctx:  t.Context(),
		},
		{
			name: "Success_Connected",
			c: &ContentClient{
				s3Client: &SpyS3Client{},
			},
			ctx: t.Context(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			err := tc.c.Disconnect(tc.ctx)

			assert.NoError(t, err)
			assert.Nil(t, tc.c.s3Client)
		})
	}
}

func TestContentClient_CheckHealth(t *testing.T) {
	tests := []struct {
		name          string
		c             *ContentClient
		ctx           context.Context
		expectedError string
	}{
		{
			name: "NotConnected",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
			},
			ctx:           context.Background(),
			expectedError: "content: Connect must be called first",
		},
		{
			name: "HeadBucketFails",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
				s3Client: &SpyS3Client{
					HeadBucketCalls: []HeadBucketCall{
						{OutError: errors.New("connection refused")},
					},
				},
			},
			ctx:           context.Background(),
			expectedError: "cannot reach bucket files: connection refused",
		},
		{
			name: "Success",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
				s3Client: &SpyS3Client{
					HeadBucketCalls: []HeadBucketCall{
						{OutOutput: &s3.HeadBucketOutput{}},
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

			if tc.expectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestContentClient_Put(t *testing.T) {
	id := uuid.MustParse("11111111-2222-4333-8444-555555555555")

	tests := []struct {
		name          string
		c             *ContentClient
		ctx           context.Context
		id            uuid.UUID
		contentType   string
		content       []byte
		expectedError string
	}{
		{
			name: "NotConnected",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
			},
			ctx:           context.Background(),
			id:            id,
			contentType:   "text/plain",
			content:       []byte("Hello, World!"),
			expectedError: "content: Connect must be called first",
		},
		{
			name: "PutObjectFails",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
				s3Client: &SpyS3Client{
					PutObjectCalls: []PutObjectCall{
						{OutError: errors.New("connection refused")},
					},
				},
			},
			ctx:           context.Background(),
			id:            id,
			contentType:   "text/plain",
			content:       []byte("Hello, World!"),
			expectedError: "cannot put file content 11111111-2222-4333-8444-555555555555: connection refused",
		},
		{
			name: "Success",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
				s3Client: &SpyS3Client{
					PutObjectCalls: []PutObjectCall{
						{OutOutput: &s3.PutObjectOutput{}},
					},
				},
			},
			ctx:         context.Background(),
			id:          id,
			contentType: "text/plain",
			content:     []byte("Hello, World!"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			err := tc.c.Put(tc.ctx, tc.id, tc.contentType, tc.content)

			if tc.expectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestContentClient_Get(t *testing.T) {
	id := uuid.MustParse("01a29f1a-4fd9-7835-909c-efced757e117")

	tests := []struct {
		name            string
		c               *ContentClient
		ctx             context.Context
		id              uuid.UUID
		expectedError   string
		expectedContent string
	}{
		{
			name: "NotConnected",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
			},
			ctx:           context.Background(),
			id:            id,
			expectedError: "content: Connect must be called first",
		},
		{
			name: "GetObjectFails",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
				s3Client: &SpyS3Client{
					GetObjectCalls: []GetObjectCall{
						{OutError: errors.New("connection refused")},
					},
				},
			},
			ctx:           context.Background(),
			id:            id,
			expectedError: "cannot get file content 01a29f1a-4fd9-7835-909c-efced757e117: connection refused",
		},
		{
			name: "NotFound",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
				s3Client: &SpyS3Client{
					GetObjectCalls: []GetObjectCall{
						{OutError: &types.NoSuchKey{}},
					},
				},
			},
			ctx:           context.Background(),
			id:            id,
			expectedError: "cannot get file content 01a29f1a-4fd9-7835-909c-efced757e117: file content not found",
		},
		{
			name: "Success",
			c: &ContentClient{
				config: ContentConfig{Bucket: "files"},
				s3Client: &SpyS3Client{
					GetObjectCalls: []GetObjectCall{
						{
							OutOutput: &s3.GetObjectOutput{
								Body: io.NopCloser(strings.NewReader("Hello, World!")),
							},
						},
					},
				},
			},
			ctx:             context.Background(),
			id:              id,
			expectedContent: "Hello, World!",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.metrics.opDuration = noop.Int64Histogram{}

			body, err := tc.c.Get(tc.ctx, tc.id)

			if tc.expectedError != "" {
				assert.Nil(t, body)
				assert.EqualError(t, err, tc.expectedError)
				return
			}

			assert.NoError(t, err)

			content, err := io.ReadAll(body)

			assert.NoError(t, err)
			assert.Equal(t, tc.expectedContent, string(content))
			assert.NoError(t, body.Close())
		})
	}
}

// -------------------------------------------------- Test Doubles --------------------------------------------------

type (
	SpyS3Client struct {
		HeadBucketIndex int
		HeadBucketCalls []HeadBucketCall

		CreateBucketIndex int
		CreateBucketCalls []CreateBucketCall

		PutObjectIndex int
		PutObjectCalls []PutObjectCall

		GetObjectIndex int
		GetObjectCalls []GetObjectCall
	}

	HeadBucketCall struct {
		InCtx     context.Context
		InInput   *s3.HeadBucketInput
		InOpts    []func(*s3.Options)
		OutOutput *s3.HeadBucketOutput
		OutError  error
	}

	CreateBucketCall struct {
		InCtx     context.Context
		InInput   *s3.CreateBucketInput
		InOpts    []func(*s3.Options)
		OutOutput *s3.CreateBucketOutput
		OutError  error
	}

	PutObjectCall struct {
		InCtx     context.Context
		InInput   *s3.PutObjectInput
		InOpts    []func(*s3.Options)
		OutOutput *s3.PutObjectOutput
		OutError  error
	}

	GetObjectCall struct {
		InCtx     context.Context
		InInput   *s3.GetObjectInput
		InOpts    []func(*s3.Options)
		OutOutput *s3.GetObjectOutput
		OutError  error
	}
)

func (s *SpyS3Client) HeadBucket(ctx context.Context, input *s3.HeadBucketInput, opts ...func(*s3.Options)) (*s3.HeadBucketOutput, error) {
	if s.HeadBucketIndex >= len(s.HeadBucketCalls) {
		panic("HeadBucket called more times than expected")
	}

	i := s.HeadBucketIndex
	s.HeadBucketIndex++

	s.HeadBucketCalls[i].InCtx = ctx
	s.HeadBucketCalls[i].InInput = input
	s.HeadBucketCalls[i].InOpts = opts

	return s.HeadBucketCalls[i].OutOutput, s.HeadBucketCalls[i].OutError
}

func (s *SpyS3Client) CreateBucket(ctx context.Context, input *s3.CreateBucketInput, opts ...func(*s3.Options)) (*s3.CreateBucketOutput, error) {
	if s.CreateBucketIndex >= len(s.CreateBucketCalls) {
		panic("CreateBucket called more times than expected")
	}

	i := s.CreateBucketIndex
	s.CreateBucketIndex++

	s.CreateBucketCalls[i].InCtx = ctx
	s.CreateBucketCalls[i].InInput = input
	s.CreateBucketCalls[i].InOpts = opts

	return s.CreateBucketCalls[i].OutOutput, s.CreateBucketCalls[i].OutError
}

func (s *SpyS3Client) PutObject(ctx context.Context, input *s3.PutObjectInput, opts ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	if s.PutObjectIndex >= len(s.PutObjectCalls) {
		panic("PutObject called more times than expected")
	}

	i := s.PutObjectIndex
	s.PutObjectIndex++

	s.PutObjectCalls[i].InCtx = ctx
	s.PutObjectCalls[i].InInput = input
	s.PutObjectCalls[i].InOpts = opts

	return s.PutObjectCalls[i].OutOutput, s.PutObjectCalls[i].OutError
}

func (s *SpyS3Client) GetObject(ctx context.Context, input *s3.GetObjectInput, opts ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	if s.GetObjectIndex >= len(s.GetObjectCalls) {
		panic("GetObject called more times than expected")
	}

	i := s.GetObjectIndex
	s.GetObjectIndex++

	s.GetObjectCalls[i].InCtx = ctx
	s.GetObjectCalls[i].InInput = input
	s.GetObjectCalls[i].InOpts = opts

	return s.GetObjectCalls[i].OutOutput, s.GetObjectCalls[i].OutError
}
