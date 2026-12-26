//go:build system

// The system tests for the service as a whole.
//
// System tests run against the service container started by compose, together with its dependencies,
// and call into it only through its public APIs: the gRPC service and the system HTTP server.
//
// The tests are behind the system build tag, and their names start with TestSystem_.
// Run them with:
//
//	make test-system
//
// The addresses are read from the following environment variables,
// and default to the ports published in compose.yaml:
//
//	SERVICE_ADDR  (default: localhost:8080)
//	SYSTEM_URL    (default: http://localhost:9090)
//
// Tests must be independent of each other: each test creates the files it needs.

package system

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	healthv1 "google.golang.org/grpc/health/grpc_health_v1"

	filev1 "grpc-service-layered/gen/file/v1"
)

const (
	timeout      = 30 * time.Second
	readyTimeout = 60 * time.Second

	// The size of the content chunks sent on an upload.
	chunkSize = 32 * 1024
)

var (
	serviceAddr = getenv("SERVICE_ADDR", "localhost:8080")
	systemURL   = getenv("SYSTEM_URL", "http://localhost:9090")
)

// TestMain waits until the service is ready before running the tests.
func TestMain(m *testing.M) {
	// Global setup
	if err := waitUntilReady(readyTimeout); err != nil {
		fmt.Fprintln(os.Stderr, "service is not ready:", err)
		os.Exit(1)
	}

	// Run all tests
	code := m.Run()

	// Global teardown

	os.Exit(code)
}

func TestSystem_HTTP_Endpoints(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{"Live", "/live"},
		{"Ready", "/ready"},
		{"Metrics", "/metrics"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, systemURL+tc.path, nil)
			require.NoError(t, err)

			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusOK, resp.StatusCode)
		})
	}
}

func TestSystem_gRPC_Health(t *testing.T) {
	ctx, conn := newSystemConn(t)
	client := healthv1.NewHealthClient(conn)

	resp, err := client.Check(ctx, &healthv1.HealthCheckRequest{})

	require.NoError(t, err)
	assert.Equal(t, healthv1.HealthCheckResponse_SERVING, resp.GetStatus())
}

func TestSystem_gRPC_GetFileMetadata(t *testing.T) {
	ctx, conn := newSystemConn(t)
	client := filev1.NewFileServiceClient(conn)

	content := randomContent(1024)
	uploaded, err := uploadFile(ctx, client,
		&filev1.UploadFileMetadata{
			Name:        "greeting.txt",
			ContentType: "text/plain",
			SizeBytes:   int64(len(content)),
		},
		content,
	)

	require.NoError(t, err)

	t.Run("Success", func(t *testing.T) {
		resp, err := client.GetFileMetadata(ctx, &filev1.GetFileMetadataRequest{
			FileUuid: uploaded.GetUuid(),
		})

		require.NoError(t, err)
		assertEqualMetadata(t, uploaded, resp.GetMetadata())
	})

	t.Run("InvalidUUID", func(t *testing.T) {
		_, err := client.GetFileMetadata(ctx, &filev1.GetFileMetadataRequest{
			FileUuid: "invalid",
		})

		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("NotFound", func(t *testing.T) {
		_, err := client.GetFileMetadata(ctx, &filev1.GetFileMetadataRequest{
			FileUuid: uuid.NewV7().String(),
		})

		assert.Equal(t, codes.NotFound, status.Code(err))
	})
}

func TestSystem_gRPC_UploadFile(t *testing.T) {
	ctx, conn := newSystemConn(t)
	client := filev1.NewFileServiceClient(conn)

	t.Run("Create", func(t *testing.T) {
		content := randomContent(3*chunkSize + 100)

		created, err := uploadFile(ctx, client,
			&filev1.UploadFileMetadata{
				Name:        "data.bin",
				ContentType: "application/octet-stream",
				SizeBytes:   int64(len(content)),
			},
			content,
		)

		require.NoError(t, err)

		assert.NotEmpty(t, created.GetUuid())
		assert.Equal(t, "data.bin", created.GetName())
		assert.Equal(t, "application/octet-stream", created.GetContentType())
		assert.Equal(t, int64(len(content)), created.GetSizeBytes())
		assert.Equal(t, checksum(content), created.GetChecksumSha256())
		assert.Equal(t, created.GetCreatedAt().AsTime(), created.GetUpdatedAt().AsTime())
	})

	t.Run("Replace", func(t *testing.T) {
		first := randomContent(512)
		created, err := uploadFile(ctx, client,
			&filev1.UploadFileMetadata{
				Name:        "README.txt",
				ContentType: "text/plain",
				SizeBytes:   int64(len(first)),
			},
			first,
		)

		require.NoError(t, err)

		second := randomContent(2048)
		replaced, err := uploadFile(ctx, client,
			&filev1.UploadFileMetadata{
				Name:                     "README.md",
				ContentType:              "text/markdown",
				SizeBytes:                int64(len(second)),
				FileUuid:                 created.GetUuid(),
				LastSyncedChecksumSha256: created.GetChecksumSha256(),
			},
			second,
		)

		require.NoError(t, err)

		assert.Equal(t, created.GetUuid(), replaced.GetUuid())
		assert.Equal(t, "README.md", replaced.GetName())
		assert.Equal(t, "text/markdown", replaced.GetContentType())
		assert.Equal(t, int64(len(second)), replaced.GetSizeBytes())
		assert.Equal(t, checksum(second), replaced.GetChecksumSha256())
		assert.Equal(t, created.GetCreatedAt().AsTime(), replaced.GetCreatedAt().AsTime())
		assert.False(t, replaced.GetUpdatedAt().AsTime().Before(created.GetUpdatedAt().AsTime()))

		_, downloaded, err := downloadFile(ctx, client, created.GetUuid())
		assert.Equal(t, second, downloaded)
	})

	t.Run("TooLarge", func(t *testing.T) {
		_, err := uploadFile(ctx, client,
			&filev1.UploadFileMetadata{
				Name:        "large.bin",
				ContentType: "application/octet-stream",
				SizeBytes:   1 << 30,
			},
			nil,
		)

		assert.Equal(t, codes.ResourceExhausted, status.Code(err))
	})

	t.Run("SizeMismatch", func(t *testing.T) {
		content := randomContent(512)
		_, err := uploadFile(ctx, client,
			&filev1.UploadFileMetadata{
				Name:        "short.txt",
				ContentType: "text/plain",
				SizeBytes:   int64(len(content)) + 1,
			},
			content,
		)

		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("NotFound", func(t *testing.T) {
		content := randomContent(512)
		_, err := uploadFile(ctx, client,
			&filev1.UploadFileMetadata{
				Name:                     "missing.txt",
				ContentType:              "text/plain",
				SizeBytes:                int64(len(content)),
				FileUuid:                 uuid.NewV7().String(),
				LastSyncedChecksumSha256: checksum(content),
			},
			content,
		)

		assert.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("StaleChecksum", func(t *testing.T) {
		first := randomContent(512)
		created, err := uploadFile(ctx, client,
			&filev1.UploadFileMetadata{
				Name:        "README.txt",
				ContentType: "text/plain",
				SizeBytes:   int64(len(first)),
			},
			first,
		)

		require.NoError(t, err)

		second := randomContent(512)
		_, err = uploadFile(ctx, client,
			&filev1.UploadFileMetadata{
				Name:                     "README.txt",
				ContentType:              "text/plain",
				SizeBytes:                int64(len(second)),
				FileUuid:                 created.GetUuid(),
				LastSyncedChecksumSha256: checksum([]byte("stale")),
			},
			second,
		)

		assert.Equal(t, codes.Aborted, status.Code(err))

		// The server's copy is unchanged.
		_, downloaded, _ := downloadFile(ctx, client, created.GetUuid())
		assert.Equal(t, first, downloaded)
	})
}

func TestSystem_gRPC_DownloadFile(t *testing.T) {
	ctx, conn := newSystemConn(t)
	client := filev1.NewFileServiceClient(conn)

	t.Run("Success", func(t *testing.T) {
		content := randomContent(200 * 1024)
		uploaded, err := uploadFile(ctx, client,
			&filev1.UploadFileMetadata{
				Name:        "image.png",
				ContentType: "image/png",
				SizeBytes:   int64(len(content)),
			},
			content,
		)

		require.NoError(t, err)

		gotMeta, gotContent, err := downloadFile(ctx, client, uploaded.GetUuid())
		require.NoError(t, err)

		assertEqualMetadata(t, uploaded, gotMeta)
		assert.Equal(t, content, gotContent)
	})

	t.Run("InvalidUUID", func(t *testing.T) {
		_, _, err := downloadFile(ctx, client, "invalid")

		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("NotFound", func(t *testing.T) {
		_, _, err := downloadFile(ctx, client, uuid.NewV7().String())

		assert.Equal(t, codes.NotFound, status.Code(err))
	})
}

func TestSystem_gRPC_SyncFiles(t *testing.T) {
	ctx, conn := newSystemConn(t)
	client := filev1.NewFileServiceClient(conn)

	content := randomContent(1024)
	uploaded, err := uploadFile(ctx, client,
		&filev1.UploadFileMetadata{
			Name:        "notes.txt",
			ContentType: "text/plain",
			SizeBytes:   int64(len(content)),
		},
		content,
	)

	require.NoError(t, err)

	missingUUID := uuid.NewV7().String()
	serverChecksum := uploaded.GetChecksumSha256()
	oldChecksum, newChecksum := checksum([]byte("old")), checksum([]byte("new"))

	tests := []struct {
		name               string
		fileUUID           string
		lastSyncedChecksum string
		currentChecksum    string
		expectedAction     filev1.SyncFilesResponse_Action
	}{
		{"UpToDate", uploaded.GetUuid(), serverChecksum, serverChecksum, filev1.SyncFilesResponse_ACTION_OK},
		{"ClientChanged", uploaded.GetUuid(), serverChecksum, newChecksum, filev1.SyncFilesResponse_ACTION_UPLOAD},
		{"ServerChanged", uploaded.GetUuid(), oldChecksum, oldChecksum, filev1.SyncFilesResponse_ACTION_DOWNLOAD},
		{"BothChanged", uploaded.GetUuid(), oldChecksum, newChecksum, filev1.SyncFilesResponse_ACTION_CONFLICT},
		{"Deleted", missingUUID, oldChecksum, oldChecksum, filev1.SyncFilesResponse_ACTION_DELETE},
		{"DeletedAndClientChanged", missingUUID, oldChecksum, newChecksum, filev1.SyncFilesResponse_ACTION_CONFLICT},
	}

	// Send every request on one stream, as a client syncing all of its files would.
	stream, err := client.SyncFiles(ctx)
	require.NoError(t, err)

	for _, tc := range tests {
		err := stream.Send(&filev1.SyncFilesRequest{
			FileUuid:                 tc.fileUUID,
			LastSyncedChecksumSha256: tc.lastSyncedChecksum,
			CurrentChecksumSha256:    tc.currentChecksum,
		})
		require.NoError(t, err)
	}

	require.NoError(t, stream.CloseSend())

	// The server answers the requests in the order it receives them.
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := stream.Recv()
			require.NoError(t, err)

			assert.Equal(t, tc.fileUUID, resp.GetFileUuid())
			assert.Equal(t, tc.expectedAction, resp.GetAction())
		})
	}

	_, err = stream.Recv()
	assert.ErrorIs(t, err, io.EOF)
}

// -------------------------------------------------- Test Helpers --------------------------------------------------

func getenv(key, val string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}

	return val
}

// waitUntilReady polls the readiness endpoint until it returns 200 OK or the timeout expires.
func waitUntilReady(timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	var lastErr error

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, systemURL+"/ready", nil)
		if err != nil {
			return err
		}

		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			if _ = resp.Body.Close(); resp.StatusCode == http.StatusOK {
				return nil
			}
			err = fmt.Errorf("GET %s/ready returned %s", systemURL, resp.Status)
		}

		lastErr = err

		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), lastErr)
		case <-ticker.C:
		}
	}
}

// newSystemConn returns a gRPC connection to the service and a context that bounds the test.
// The connection is closed when the test finishes.
func newSystemConn(t *testing.T) (context.Context, *grpc.ClientConn) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	t.Cleanup(cancel)

	conn, err := grpc.NewClient(serviceAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)

	t.Cleanup(func() {
		assert.NoError(t, conn.Close())
	})

	return ctx, conn
}

// uploadFile streams the metadata followed by the content in chunks, and returns the service's response.
func uploadFile(ctx context.Context, client filev1.FileServiceClient, meta *filev1.UploadFileMetadata, content []byte) (*filev1.FileMetadata, error) {
	stream, err := client.UploadFile(ctx)
	if err != nil {
		return nil, err
	}

	req := &filev1.UploadFileRequest{
		Data: &filev1.UploadFileRequest_Metadata{Metadata: meta},
	}

	// An error from Send means the stream is broken, and CloseAndRecv returns the actual status.
	if err := stream.Send(req); err != nil {
		_, err = stream.CloseAndRecv()
		return nil, err
	}

	for offset := 0; offset < len(content); offset += chunkSize {
		end := min(offset+chunkSize, len(content))
		req := &filev1.UploadFileRequest{
			Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{
				Data:   content[offset:end],
				Offset: int64(offset),
			}},
		}

		if err := stream.Send(req); err != nil {
			_, err = stream.CloseAndRecv()
			return nil, err
		}
	}

	resp, err := stream.CloseAndRecv()
	if err != nil {
		return nil, err
	}

	return resp.GetMetadata(), nil
}

// downloadFile receives the metadata followed by the content in chunks, and checks that the chunks are contiguous.
func downloadFile(ctx context.Context, client filev1.FileServiceClient, fileUUID string) (*filev1.FileMetadata, []byte, error) {
	req := &filev1.DownloadFileRequest{
		FileUuid: fileUUID,
	}

	stream, err := client.DownloadFile(ctx, req)
	if err != nil {
		return nil, nil, err
	}

	var (
		meta    *filev1.FileMetadata
		content = []byte{}
	)

	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return nil, nil, err
		}

		if meta == nil {
			if meta = resp.GetMetadata(); meta == nil {
				return nil, nil, errors.New("first message does not carry metadata")
			}
			continue
		}

		chunk := resp.GetChunk()
		if chunk == nil {
			return nil, nil, errors.New("subsequent message does not carry a chunk")
		}

		if chunk.GetOffset() != int64(len(content)) {
			return nil, nil, fmt.Errorf("chunk at offset %d, expected %d", chunk.GetOffset(), len(content))
		}

		content = append(content, chunk.GetData()...)
	}

	if meta == nil {
		return nil, nil, errors.New("no message received")
	}

	return meta, content, nil
}

func randomContent(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)

	return b
}

func checksum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func assertEqualMetadata(t *testing.T, expected, actual *filev1.FileMetadata) {
	t.Helper()

	require.NotNil(t, actual)
	assert.Equal(t, expected.GetUuid(), actual.GetUuid())
	assert.Equal(t, expected.GetName(), actual.GetName())
	assert.Equal(t, expected.GetContentType(), actual.GetContentType())
	assert.Equal(t, expected.GetSizeBytes(), actual.GetSizeBytes())
	assert.Equal(t, expected.GetChecksumSha256(), actual.GetChecksumSha256())
	assert.Equal(t, expected.GetCreatedAt().AsTime(), actual.GetCreatedAt().AsTime())
	assert.Equal(t, expected.GetUpdatedAt().AsTime(), actual.GetUpdatedAt().AsTime())
}
