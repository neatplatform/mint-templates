package file

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"

	"github.com/neatplatform/mint/database/pg"

	"grpc-service-layered/internal/store/metadata"

	filemodel "grpc-service-layered/internal/model/file"
)

func TestNew(t *testing.T) {
	t.Run("OK", func(t *testing.T) {
		metadataStore := &SpyMetadataStore{}
		contentClient := &SpyContentClient{}

		c := New(metadataStore, contentClient)

		assert.IsType(t, &controller{}, c)

		ctrl, ok := c.(*controller)
		assert.True(t, ok)
		assert.Same(t, metadataStore, ctrl.metadataStore)
		assert.Same(t, contentClient, ctrl.contentClient)
	})
}

func TestController_GetFileMetadata(t *testing.T) {
	id := uuid.MustParse("01a29fcc-d6df-7ef1-a804-8136492cbd4c")
	md := &filemodel.FileMetadata{
		UUID:        id,
		Name:        "README.md",
		ContentType: "text/markdown",
		Size:        4096,
		Checksum:    checksumA,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}

	tests := []struct {
		name          string
		c             *controller
		ctx           context.Context
		req           *filemodel.GetFileMetadataRequest
		expectedResp  *filemodel.GetFileMetadataResponse
		expectedError string
	}{
		{
			name: "GetMetadataError",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			ctx:           context.Background(),
			req:           &filemodel.GetFileMetadataRequest{UUID: id},
			expectedError: "connection reset by peer",
		},
		{
			name: "NotFound",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutError: fmt.Errorf("cannot get metadata: %w", pg.ErrNotFound)},
					},
				},
			},
			ctx:           context.Background(),
			req:           &filemodel.GetFileMetadataRequest{UUID: id},
			expectedError: "file not found: 01a29fcc-d6df-7ef1-a804-8136492cbd4c",
		},
		{
			name: "Success",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: md},
					},
				},
			},
			ctx:          context.Background(),
			req:          &filemodel.GetFileMetadataRequest{UUID: id},
			expectedResp: &filemodel.GetFileMetadataResponse{Metadata: *md},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.c.GetFileMetadata(tc.ctx, tc.req)

			if tc.expectedError != "" {
				assert.Nil(t, resp)
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResp, resp)
			}
		})
	}
}

func TestController_UploadFile_New(t *testing.T) {
	canceled, cancel := context.WithCancelCause(context.Background())
	cancel(errors.New("client disconnected"))

	reqs := buildUploadRequests(nil,
		&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
		&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, ")}},
		&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 7, Data: []byte("World!")}},
	)

	meta := &filemodel.FileMetadata{
		UUID:        uuid.NewV7(),
		Name:        "README.md",
		ContentType: "text/markdown",
		Size:        13,
		Checksum:    checksumA,
		CreatedAt:   createdAt,
		UpdatedAt:   createdAt,
	}

	emptyMD := &filemodel.FileMetadata{
		UUID:        uuid.NewV7(),
		Name:        "README.md",
		ContentType: "text/markdown",
		Size:        0,
		Checksum:    checksumB,
		CreatedAt:   createdAt,
		UpdatedAt:   createdAt,
	}

	tests := []struct {
		name          string
		c             *controller
		ctx           context.Context
		reqs          iter.Seq2[*filemodel.UploadFileRequest, error]
		expectedResp  *filemodel.UploadFileResponse
		expectedError string
	}{
		{
			name: "NoMessage",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          buildUploadRequests(nil),
			expectedError: "invalid upload: no message received",
		},
		{
			name: "StreamError_BeforeMetadata",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          buildUploadRequests(errors.New("stream reset")),
			expectedError: "stream reset",
		},
		{
			name: "StreamError_AfterFirstChunk",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(errors.New("stream reset"),
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello")}},
			),
			expectedError: "stream reset",
		},
		{
			name: "FirstMessageNotMetadata",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, World!")}},
			),
			expectedError: "invalid upload: first message must carry metadata",
		},
		{
			name: "SizeTooLarge",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: maxUploadSize + 1}},
			),
			expectedError: "file too large: exceeds the 1048576 bytes limit",
		},
		{
			name: "SubsequentMessageNotChunk",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
			),
			expectedError: "invalid upload: subsequent messages must carry a chunk",
		},
		{
			name: "UnexpectedChunkOffset",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, ")}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 8, Data: []byte("World!")}},
			),
			expectedError: "invalid upload: expected chunk at offset 7",
		},
		{
			name: "ContentLargerThanSize",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 12}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, ")}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 7, Data: []byte("World!")}},
			),
			expectedError: "invalid upload: content exceeds the declared size of 12 bytes",
		},
		{
			name: "ContentSmallerThanSize",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 14}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, World!")}},
			),
			expectedError: "invalid upload: did not receive the declared size of 14 bytes",
		},
		{
			name: "NewFile_CreateMetadataError",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					CreateCalls: []SpyMetadataStore_CreateCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "connection reset by peer",
		},
		{
			name: "NewFile_PutContentError_DeleteMetadataSuccess",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					CreateCalls: []SpyMetadataStore_CreateCall{
						{OutFileMetadata: meta},
					},
					DeleteCalls: []SpyMetadataStore_DeleteCall{
						{OutError: nil},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("service unavailable")},
					},
				},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "service unavailable",
		},
		{
			name: "NewFile_PutContentError_DeleteMetadataError",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					CreateCalls: []SpyMetadataStore_CreateCall{
						{OutFileMetadata: meta},
					},
					DeleteCalls: []SpyMetadataStore_DeleteCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("service unavailable")},
					},
				},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "service unavailable\nconnection reset by peer",
		},
		{
			name: "NewFile_PutContentError_ContextCanceled_DeleteMetadataSuccess",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					CreateCalls: []SpyMetadataStore_CreateCall{
						{OutFileMetadata: meta},
					},
					DeleteCalls: []SpyMetadataStore_DeleteCall{
						{OutError: nil},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("request canceled")},
					},
				},
			},
			ctx:           canceled,
			reqs:          reqs,
			expectedError: "request canceled",
		},
		{
			name: "NewFile_Success",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					CreateCalls: []SpyMetadataStore_CreateCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: nil},
					},
				},
			},
			ctx:          context.Background(),
			reqs:         reqs,
			expectedResp: &filemodel.UploadFileResponse{Metadata: *meta},
		},
		{
			name: "NewFile_Success_EmptyFile",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					CreateCalls: []SpyMetadataStore_CreateCall{
						{OutFileMetadata: emptyMD},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: nil},
					},
				},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 0}},
			),
			expectedResp: &filemodel.UploadFileResponse{Metadata: *emptyMD},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.c.UploadFile(tc.ctx, tc.reqs)

			if tc.expectedError != "" {
				assert.Nil(t, resp)
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResp, resp)
			}
		})
	}
}

func TestController_UploadFile_Existing(t *testing.T) {
	canceled, cancel := context.WithCancelCause(context.Background())
	cancel(errors.New("client disconnected"))

	id := uuid.MustParse("01a2a3e8-7df8-7726-b833-4bbc170db241")

	curr := &filemodel.FileMetadata{UUID: id, Name: "README.md", ContentType: "text/markdown", Size: 13, Checksum: checksumA, CreatedAt: createdAt, UpdatedAt: createdAt}
	updated := &filemodel.FileMetadata{UUID: id, Name: "README.md", ContentType: "text/markdown", Size: 20, Checksum: checksumB, CreatedAt: createdAt, UpdatedAt: createdAt}

	reqs := buildUploadRequests(nil,
		&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 20, UUID: id, LastSyncedChecksum: checksumA}},
		&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Welcome back, World!")}},
	)

	tests := []struct {
		name          string
		c             *controller
		ctx           context.Context
		reqs          iter.Seq2[*filemodel.UploadFileRequest, error]
		expectedResp  *filemodel.UploadFileResponse
		expectedError string
	}{
		{
			name: "NoMessage",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          buildUploadRequests(nil),
			expectedError: "invalid upload: no message received",
		},
		{
			name: "StreamError_BeforeMetadata",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          buildUploadRequests(errors.New("stream reset")),
			expectedError: "stream reset",
		},
		{
			name: "StreamError_AfterFirstChunk",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(errors.New("stream reset"),
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello")}},
			),
			expectedError: "stream reset",
		},
		{
			name: "FirstMessageNotMetadata",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, World!")}},
			),
			expectedError: "invalid upload: first message must carry metadata",
		},
		{
			name: "SizeTooLarge",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: maxUploadSize + 1}},
			),
			expectedError: "file too large: exceeds the 1048576 bytes limit",
		},
		{
			name: "SubsequentMessageNotChunk",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
			),
			expectedError: "invalid upload: subsequent messages must carry a chunk",
		},
		{
			name: "UnexpectedChunkOffset",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, ")}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 8, Data: []byte("World!")}},
			),
			expectedError: "invalid upload: expected chunk at offset 7",
		},
		{
			name: "ContentLargerThanSize",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 12}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, ")}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 7, Data: []byte("World!")}},
			),
			expectedError: "invalid upload: content exceeds the declared size of 12 bytes",
		},
		{
			name: "ContentSmallerThanSize",
			c: &controller{
				metadataStore: &SpyMetadataStore{},
				contentClient: &SpyContentClient{},
			},
			ctx: context.Background(),
			reqs: buildUploadRequests(nil,
				&filemodel.UploadFileRequest{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 14}},
				&filemodel.UploadFileRequest{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, World!")}},
			),
			expectedError: "invalid upload: did not receive the declared size of 14 bytes",
		},
		{
			name: "ExistingFile_GetMetadataError",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "connection reset by peer",
		},
		{
			name: "ExistingFile_NotFound",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutError: fmt.Errorf("cannot access metadata: %w", pg.ErrNotFound)},
					},
				},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "file not found: 01a2a3e8-7df8-7726-b833-4bbc170db241",
		},
		{
			name: "ExistingFile_ServerChanged",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: &filemodel.FileMetadata{UUID: id, Name: "CHANGED.md", ContentType: "text/markdown", Size: 4096, Checksum: checksumB, CreatedAt: createdAt, UpdatedAt: updatedAt}},
					},
				},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "file changed since last sync: 01a2a3e8-7df8-7726-b833-4bbc170db241",
		},
		{
			name: "ExistingFile_UpdateMetadataError",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataStore_UpdateCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "connection reset by peer",
		},
		{
			name: "ExistingFile_ConcurrentChange",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataStore_UpdateCall{
						{OutError: fmt.Errorf("cannot access metadata: %w", pg.ErrNotFound)},
					},
				},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "file changed since last sync: 01a2a3e8-7df8-7726-b833-4bbc170db241",
		},
		{
			name: "ExistingFile_PutContentError_UpdateMetadataSuccess",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataStore_UpdateCall{
						{OutFileMetadata: updated},
						{OutFileMetadata: curr},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("service unavailable")},
					},
				},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "service unavailable",
		},
		{
			name: "ExistingFile_PutContentError_UpdateMetadataError",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataStore_UpdateCall{
						{OutFileMetadata: updated},
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("service unavailable")},
					},
				},
			},
			ctx:           context.Background(),
			reqs:          reqs,
			expectedError: "service unavailable\nconnection reset by peer",
		},
		{
			name: "ExistingFile_PutContentError_ContextCanceled_UpdateMetadataSuccess",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataStore_UpdateCall{
						{OutFileMetadata: updated},
						{OutFileMetadata: curr},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("service unavailable")},
					},
				},
			},
			ctx:           canceled,
			reqs:          reqs,
			expectedError: "service unavailable",
		},
		{
			name: "ExistingFile_Success",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataStore_UpdateCall{
						{OutFileMetadata: updated},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: nil},
					},
				},
			},
			ctx:          context.Background(),
			reqs:         reqs,
			expectedResp: &filemodel.UploadFileResponse{Metadata: *updated},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.c.UploadFile(tc.ctx, tc.reqs)

			if tc.expectedError != "" {
				assert.Nil(t, resp)
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResp, resp)
			}
		})
	}
}

func buildUploadRequests(err error, reqs ...*filemodel.UploadFileRequest) iter.Seq2[*filemodel.UploadFileRequest, error] {
	return func(yield func(*filemodel.UploadFileRequest, error) bool) {
		for _, req := range reqs {
			if !yield(req, nil) {
				return
			}
		}

		if err != nil {
			yield(nil, err)
		}
	}
}

func TestController_DownloadFile(t *testing.T) {
	id := uuid.MustParse("01a2a015-fd52-77ae-bd3d-ff83b4e5de38")

	meta := &filemodel.FileMetadata{
		UUID:        id,
		Name:        "README.md",
		ContentType: "text/markdown",
		Size:        13,
		Checksum:    checksumA,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}

	largeContent := bytes.Repeat([]byte("a"), 1.5*downloadChunkSize)
	largeMeta := &filemodel.FileMetadata{
		UUID:        id,
		Name:        "README.md",
		ContentType: "text/markdown",
		Size:        int64(len(largeContent)),
		Checksum:    checksumA,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}

	emptyMeta := &filemodel.FileMetadata{
		UUID:        id,
		Name:        "README.md",
		ContentType: "text/markdown",
		Size:        0,
		Checksum:    checksumB,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}

	tests := []struct {
		name          string
		c             *controller
		ctx           context.Context
		req           *filemodel.DownloadFileRequest
		stopAfter     int // Stop consuming after this many responses (zero means consume all)
		expectedResps []*filemodel.DownloadFileResponse
		expectedError string
	}{
		{
			name: "GetMetadataError",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			req:           &filemodel.DownloadFileRequest{UUID: id},
			expectedError: "connection reset by peer",
		},
		{
			name: "NotFound",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutError: fmt.Errorf("cannot get metadata: %w", pg.ErrNotFound)},
					},
				},
				contentClient: &SpyContentClient{},
			},
			ctx:           context.Background(),
			req:           &filemodel.DownloadFileRequest{UUID: id},
			expectedError: "file not found: 01a2a015-fd52-77ae-bd3d-ff83b4e5de38",
		},
		{
			name: "GetContentError",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutError: errors.New("service unavailable")},
					},
				},
			},
			ctx:           context.Background(),
			req:           &filemodel.DownloadFileRequest{UUID: id},
			expectedError: "service unavailable",
		},
		{
			name: "ReadContentError_FirstChunk",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{
							OutReadCloser: io.NopCloser(
								iotest.ErrReader(errors.New("stream reset")),
							),
						},
					},
				},
			},
			ctx: context.Background(),
			req: &filemodel.DownloadFileRequest{UUID: id},
			expectedResps: []*filemodel.DownloadFileResponse{
				{Metadata: meta},
			},
			expectedError: "cannot read file content 01a2a015-fd52-77ae-bd3d-ff83b4e5de38: stream reset",
		},
		{
			name: "ReadContentError_SecondChunk",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: largeMeta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{
							OutReadCloser: io.NopCloser(
								io.MultiReader(
									bytes.NewReader(largeContent[:downloadChunkSize]),
									iotest.ErrReader(errors.New("stream reset")),
								),
							),
						},
					},
				},
			},
			ctx: context.Background(),
			req: &filemodel.DownloadFileRequest{UUID: id},
			expectedResps: []*filemodel.DownloadFileResponse{
				{Metadata: largeMeta},
				{Chunk: &filemodel.FileChunk{Offset: 0, Data: largeContent[:downloadChunkSize]}},
			},
			expectedError: "cannot read file content 01a2a015-fd52-77ae-bd3d-ff83b4e5de38: stream reset",
		},
		{
			name: "ContentSmallerThanSize",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(strings.NewReader("Hello"))},
					},
				},
			},
			ctx: context.Background(),
			req: &filemodel.DownloadFileRequest{UUID: id},
			expectedResps: []*filemodel.DownloadFileResponse{
				{Metadata: meta},
			},
			expectedError: "cannot read file content 01a2a015-fd52-77ae-bd3d-ff83b4e5de38: unexpected EOF",
		},
		{
			name: "StopAfterMetadata",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(strings.NewReader("Hello, World!"))},
					},
				},
			},
			ctx:       context.Background(),
			req:       &filemodel.DownloadFileRequest{UUID: id},
			stopAfter: 1,
			expectedResps: []*filemodel.DownloadFileResponse{
				{Metadata: meta},
			},
		},
		{
			name: "StopAfterFirstChunk",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: largeMeta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(bytes.NewReader(largeContent))},
					},
				},
			},
			ctx:       context.Background(),
			req:       &filemodel.DownloadFileRequest{UUID: id},
			stopAfter: 2,
			expectedResps: []*filemodel.DownloadFileResponse{
				{Metadata: largeMeta},
				{Chunk: &filemodel.FileChunk{Offset: 0, Data: largeContent[:downloadChunkSize]}},
			},
		},
		{
			name: "Success",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(strings.NewReader("Hello, World!"))},
					},
				},
			},
			ctx: context.Background(),
			req: &filemodel.DownloadFileRequest{UUID: id},
			expectedResps: []*filemodel.DownloadFileResponse{
				{Metadata: meta},
				{Chunk: &filemodel.FileChunk{Offset: 0, Data: []byte("Hello, World!")}},
			},
		},
		{
			name: "Success_MultipleChunks",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: largeMeta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(bytes.NewReader(largeContent))},
					},
				},
			},
			ctx: context.Background(),
			req: &filemodel.DownloadFileRequest{UUID: id},
			expectedResps: []*filemodel.DownloadFileResponse{
				{Metadata: largeMeta},
				{Chunk: &filemodel.FileChunk{Offset: 0, Data: largeContent[:downloadChunkSize]}},
				{Chunk: &filemodel.FileChunk{Offset: downloadChunkSize, Data: largeContent[downloadChunkSize:]}},
			},
		},
		{
			name: "Success_EmptyFile",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: emptyMeta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(strings.NewReader(""))},
					},
				},
			},
			ctx: context.Background(),
			req: &filemodel.DownloadFileRequest{UUID: id},
			expectedResps: []*filemodel.DownloadFileResponse{
				{Metadata: emptyMeta},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resps []*filemodel.DownloadFileResponse
			var errs []error

			// Consume the sequence, breaking early if stopAfter is set.
			for resp, err := range tc.c.DownloadFile(tc.ctx, tc.req) {
				if err == nil {
					resps = append(resps, resp)
				} else {
					errs = append(errs, err)
				}

				if tc.stopAfter > 0 && tc.stopAfter == len(resps) {
					break
				}
			}

			// Responses received before an error are verified too.
			assert.Equal(t, tc.expectedResps, resps)

			if tc.expectedError != "" {
				assert.Len(t, errs, 1)
				assert.EqualError(t, errs[0], tc.expectedError)
			} else {
				assert.Empty(t, errs)
			}
		})
	}
}

func TestController_SyncFiles(t *testing.T) {
	id := uuid.NewV7()

	meta := &filemodel.FileMetadata{
		UUID:        id,
		Name:        "README.md",
		ContentType: "text/markdown",
		Size:        4096,
		Checksum:    checksumA,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}

	tests := []struct {
		name          string
		c             *controller
		ctx           context.Context
		req           *filemodel.SyncFilesRequest
		expectedResp  *filemodel.SyncFilesResponse
		expectedError string
	}{
		{
			name: "GetMetadataError",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			ctx:           context.Background(),
			req:           &filemodel.SyncFilesRequest{UUID: id, LastSyncedChecksum: checksumA, CurrentChecksum: checksumA},
			expectedError: "connection reset by peer",
		},
		{
			name: "GetMetadataError_NotFound",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutError: fmt.Errorf("cannot get metadata: %w", pg.ErrNotFound)},
					},
				},
			},
			ctx:          context.Background(),
			req:          &filemodel.SyncFilesRequest{UUID: id, LastSyncedChecksum: checksumA, CurrentChecksum: checksumA},
			expectedResp: &filemodel.SyncFilesResponse{UUID: id, Action: filemodel.SyncActionDelete},
		},
		{
			name: "GetMetadataError_NotFound_ClientChanged",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutError: fmt.Errorf("cannot get metadata: %w", pg.ErrNotFound)},
					},
				},
			},
			ctx:          context.Background(),
			req:          &filemodel.SyncFilesRequest{UUID: id, LastSyncedChecksum: checksumA, CurrentChecksum: checksumB},
			expectedResp: &filemodel.SyncFilesResponse{UUID: id, Action: filemodel.SyncActionConflict},
		},
		{
			name: "Success_BothSidesUnchanged",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
			},
			ctx:          context.Background(),
			req:          &filemodel.SyncFilesRequest{UUID: id, LastSyncedChecksum: checksumA, CurrentChecksum: checksumA},
			expectedResp: &filemodel.SyncFilesResponse{UUID: id, Action: filemodel.SyncActionOK},
		},
		{
			name: "Success_SameChangeOnBothSides",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
			},
			ctx:          context.Background(),
			req:          &filemodel.SyncFilesRequest{UUID: id, LastSyncedChecksum: checksumB, CurrentChecksum: checksumA},
			expectedResp: &filemodel.SyncFilesResponse{UUID: id, Action: filemodel.SyncActionOK},
		},
		{
			name: "Success_ClientChanged",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
			},
			ctx:          context.Background(),
			req:          &filemodel.SyncFilesRequest{UUID: id, LastSyncedChecksum: checksumA, CurrentChecksum: checksumB},
			expectedResp: &filemodel.SyncFilesResponse{UUID: id, Action: filemodel.SyncActionUpload},
		},
		{
			name: "Success_ServerChanged",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
			},
			ctx:          context.Background(),
			req:          &filemodel.SyncFilesRequest{UUID: id, LastSyncedChecksum: checksumB, CurrentChecksum: checksumB},
			expectedResp: &filemodel.SyncFilesResponse{UUID: id, Action: filemodel.SyncActionDownload},
		},
		{
			name: "Success_BothChanged",
			c: &controller{
				metadataStore: &SpyMetadataStore{
					GetCalls: []SpyMetadataStore_GetCall{
						{OutFileMetadata: meta},
					},
				},
			},
			ctx:          context.Background(),
			req:          &filemodel.SyncFilesRequest{UUID: id, LastSyncedChecksum: checksumB, CurrentChecksum: checksumC},
			expectedResp: &filemodel.SyncFilesResponse{UUID: id, Action: filemodel.SyncActionConflict},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.c.SyncFiles(tc.ctx, tc.req)

			if tc.expectedError != "" {
				assert.Nil(t, resp)
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResp, resp)
			}
		})
	}
}

// -------------------------------------------------- Test Doubles --------------------------------------------------

const (
	checksumA = "63dbb9a032f04af6188602f0af7e6deb069fc2dfef3ee04656f16d8fe7f273a9"
	checksumB = "39678e40fe4c420dfb615fd077133ada7aca120e77cfd464430061d371287174"
	checksumC = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

var (
	createdAt = time.Date(2026, time.December, 21, 11, 8, 45, 0, time.UTC)
	updatedAt = time.Date(2026, time.December, 22, 17, 6, 36, 0, time.UTC)
)

type (
	SpyClient struct {
		OutString string

		ConnectIndex int
		ConnectCalls []ConnectCall

		DisconnectIndex int
		DisconnectCalls []DisconnectCall

		CheckHealthIndex int
		CheckHealthCalls []CheckHealthCall
	}

	ConnectCall struct {
		InCtx    context.Context
		OutError error
	}

	DisconnectCall struct {
		InCtx    context.Context
		OutError error
	}

	CheckHealthCall struct {
		InCtx    context.Context
		OutError error
	}
)

func (s *SpyClient) String() string {
	return s.OutString
}

func (s *SpyClient) Connect(ctx context.Context) error {
	if s.ConnectIndex >= len(s.ConnectCalls) {
		panic("Connect called more times than expected")
	}

	i := s.ConnectIndex
	s.ConnectIndex++

	s.ConnectCalls[i].InCtx = ctx

	return s.ConnectCalls[i].OutError
}

func (s *SpyClient) Disconnect(ctx context.Context) error {
	if s.DisconnectIndex >= len(s.DisconnectCalls) {
		panic("Disconnect called more times than expected")
	}

	i := s.DisconnectIndex
	s.DisconnectIndex++

	s.DisconnectCalls[i].InCtx = ctx

	return s.DisconnectCalls[i].OutError
}

func (s *SpyClient) CheckHealth(ctx context.Context) error {
	if s.CheckHealthIndex >= len(s.CheckHealthCalls) {
		panic("CheckHealth called more times than expected")
	}

	i := s.CheckHealthIndex
	s.CheckHealthIndex++

	s.CheckHealthCalls[i].InCtx = ctx

	return s.CheckHealthCalls[i].OutError
}

type (
	SpyMetadataStore struct {
		SpyClient

		CreateIndex int
		CreateCalls []SpyMetadataStore_CreateCall

		GetIndex int
		GetCalls []SpyMetadataStore_GetCall

		ListIndex int
		ListCalls []SpyMetadataStore_ListCall

		UpdateIndex int
		UpdateCalls []SpyMetadataStore_UpdateCall

		DeleteIndex int
		DeleteCalls []SpyMetadataStore_DeleteCall
	}

	SpyMetadataStore_CreateCall struct {
		InCtx           context.Context
		InInput         *metadata.FileMetadataInput
		OutFileMetadata *filemodel.FileMetadata
		OutError        error
	}

	SpyMetadataStore_GetCall struct {
		InCtx           context.Context
		InID            uuid.UUID
		OutFileMetadata *filemodel.FileMetadata
		OutError        error
	}

	SpyMetadataStore_ListCall struct {
		InCtx           context.Context
		InOpts          pg.PageOptions
		OutFileMetadata []*filemodel.FileMetadata
		OutError        error
	}

	SpyMetadataStore_UpdateCall struct {
		InCtx              context.Context
		InID               uuid.UUID
		InExpectedChecksum string
		InInput            *metadata.FileMetadataInput
		OutFileMetadata    *filemodel.FileMetadata
		OutError           error
	}

	SpyMetadataStore_DeleteCall struct {
		InCtx    context.Context
		InID     uuid.UUID
		OutError error
	}
)

func (s *SpyMetadataStore) Create(ctx context.Context, input *metadata.FileMetadataInput) (*filemodel.FileMetadata, error) {
	if s.CreateIndex >= len(s.CreateCalls) {
		panic("Create called more times than expected")
	}

	i := s.CreateIndex
	s.CreateIndex++

	s.CreateCalls[i].InCtx = ctx
	s.CreateCalls[i].InInput = input

	return s.CreateCalls[i].OutFileMetadata, s.CreateCalls[i].OutError
}

func (s *SpyMetadataStore) Get(ctx context.Context, id uuid.UUID) (*filemodel.FileMetadata, error) {
	if s.GetIndex >= len(s.GetCalls) {
		panic("Get called more times than expected")
	}

	i := s.GetIndex
	s.GetIndex++

	s.GetCalls[i].InCtx = ctx
	s.GetCalls[i].InID = id

	return s.GetCalls[i].OutFileMetadata, s.GetCalls[i].OutError
}

func (s *SpyMetadataStore) List(ctx context.Context, opts pg.PageOptions) ([]*filemodel.FileMetadata, error) {
	if s.ListIndex >= len(s.ListCalls) {
		panic("List called more times than expected")
	}

	i := s.ListIndex
	s.ListIndex++

	s.ListCalls[i].InCtx = ctx
	s.ListCalls[i].InOpts = opts

	return s.ListCalls[i].OutFileMetadata, s.ListCalls[i].OutError
}

func (s *SpyMetadataStore) Update(ctx context.Context, id uuid.UUID, expectedChecksum string, input *metadata.FileMetadataInput) (*filemodel.FileMetadata, error) {
	if s.UpdateIndex >= len(s.UpdateCalls) {
		panic("Update called more times than expected")
	}

	i := s.UpdateIndex
	s.UpdateIndex++

	s.UpdateCalls[i].InCtx = ctx
	s.UpdateCalls[i].InID = id
	s.UpdateCalls[i].InExpectedChecksum = expectedChecksum
	s.UpdateCalls[i].InInput = input

	return s.UpdateCalls[i].OutFileMetadata, s.UpdateCalls[i].OutError
}

func (s *SpyMetadataStore) Delete(ctx context.Context, id uuid.UUID) error {
	if s.DeleteIndex >= len(s.DeleteCalls) {
		panic("Delete called more times than expected")
	}

	i := s.DeleteIndex
	s.DeleteIndex++

	s.DeleteCalls[i].InCtx = ctx
	s.DeleteCalls[i].InID = id

	return s.DeleteCalls[i].OutError
}

type (
	SpyContentClient struct {
		SpyClient

		PutIndex int
		PutCalls []SpyContentClient_PutCall

		GetIndex int
		GetCalls []SpyContentClient_GetCall
	}

	SpyContentClient_PutCall struct {
		InCtx         context.Context
		InID          uuid.UUID
		InContentType string
		InContent     []byte
		OutError      error
	}

	SpyContentClient_GetCall struct {
		InCtx         context.Context
		InID          uuid.UUID
		OutReadCloser io.ReadCloser
		OutError      error
	}
)

func (s *SpyContentClient) Put(ctx context.Context, id uuid.UUID, contentType string, content []byte) error {
	if s.PutIndex >= len(s.PutCalls) {
		panic("Put called more times than expected")
	}

	i := s.PutIndex
	s.PutIndex++

	s.PutCalls[i].InCtx = ctx
	s.PutCalls[i].InID = id
	s.PutCalls[i].InContentType = contentType
	s.PutCalls[i].InContent = content

	return s.PutCalls[i].OutError
}

func (s *SpyContentClient) Get(ctx context.Context, id uuid.UUID) (io.ReadCloser, error) {
	if s.GetIndex >= len(s.GetCalls) {
		panic("Get called more times than expected")
	}

	i := s.GetIndex
	s.GetIndex++

	s.GetCalls[i].InCtx = ctx
	s.GetCalls[i].InID = id

	return s.GetCalls[i].OutReadCloser, s.GetCalls[i].OutError
}
