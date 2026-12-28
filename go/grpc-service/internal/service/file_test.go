package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"

	"github.com/neatplatform/mint/database/pg"
	"github.com/neatplatform/mint/grpctest"
	"google.golang.org/protobuf/types/known/timestamppb"

	"grpc-service/internal/client"

	filev1 "grpc-service/gen/file/v1"
)

func TestNewFileService(t *testing.T) {
	t.Run("OK", func(t *testing.T) {
		metadataClient := &client.MetadataClient{}
		contentClient := &client.ContentClient{}

		s := NewFileService(metadataClient, contentClient)

		assert.IsType(t, &fileService{}, s)

		fs, ok := s.(*fileService)
		assert.True(t, ok)
		assert.Same(t, metadataClient, fs.metadataClient)
		assert.Same(t, contentClient, fs.contentClient)
	})
}

func TestFileService_GetFileMetadata(t *testing.T) {
	tests := []struct {
		name          string
		s             *fileService
		ctx           context.Context
		req           *filev1.GetFileMetadataRequest
		expectedResp  *filev1.GetFileMetadataResponse
		expectedError string
	}{
		{
			name: "NilRequest",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
			},
			ctx:           context.Background(),
			req:           nil,
			expectedError: "rpc error: code = InvalidArgument desc = GetFileMetadataRequest cannot be nil",
		},
		{
			name: "InvalidRequest",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
			},
			ctx:           context.Background(),
			req:           &filev1.GetFileMetadataRequest{FileUuid: "not-a-uuid"},
			expectedError: "rpc error: code = InvalidArgument desc = GetFileMetadataRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "NotFound",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutError: fmt.Errorf("cannot get metadata: %w", pg.ErrNotFound)},
					},
				},
			},
			ctx:           context.Background(),
			req:           &filev1.GetFileMetadataRequest{FileUuid: "01a2a405-b06a-75ef-88c9-ebdca61c8104"},
			expectedError: "rpc error: code = NotFound desc = file not found: 01a2a405-b06a-75ef-88c9-ebdca61c8104",
		},
		{
			name: "GetMetadataError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			ctx:           context.Background(),
			req:           &filev1.GetFileMetadataRequest{FileUuid: "01a2a406-6820-7439-9168-220289aadfa6"},
			expectedError: "cannot get file metadata: connection reset by peer",
		},
		{
			name: "Success",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{
							OutFileMetadata: &filev1.FileMetadata{
								Uuid:           "01a2a406-cc3a-775c-b2d5-fa999442bae6",
								Name:           "README.md",
								ContentType:    "text/markdown",
								SizeBytes:      4096,
								ChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
								CreatedAt:      timestamppb.New(createdAt),
								UpdatedAt:      timestamppb.New(updatedAt),
							},
						},
					},
				},
			},
			ctx: context.Background(),
			req: &filev1.GetFileMetadataRequest{FileUuid: "01a2a406-cc3a-775c-b2d5-fa999442bae6"},
			expectedResp: &filev1.GetFileMetadataResponse{
				Metadata: &filev1.FileMetadata{
					Uuid:           "01a2a406-cc3a-775c-b2d5-fa999442bae6",
					Name:           "README.md",
					ContentType:    "text/markdown",
					SizeBytes:      4096,
					ChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:      timestamppb.New(createdAt),
					UpdatedAt:      timestamppb.New(updatedAt),
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.s.GetFileMetadata(tc.ctx, tc.req)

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

func TestFileService_UploadFile(t *testing.T) {
	ctx := context.Background()

	canceled, cancel := context.WithCancelCause(context.Background())
	cancel(errors.New("client disconnected"))

	created := &filev1.FileMetadata{
		Uuid:           "01a2a4dd-094e-773f-bb72-b8f9ad6c901b",
		Name:           "README.md",
		ContentType:    "text/markdown",
		SizeBytes:      13,
		ChecksumSha256: checksumA,
		CreatedAt:      timestamppb.New(createdAt),
		UpdatedAt:      timestamppb.New(createdAt),
	}

	empty := &filev1.FileMetadata{
		Uuid:           "01a2a4dc-6a68-7004-a9e9-c394ca5ae0b9",
		Name:           "README.md",
		ContentType:    "text/markdown",
		SizeBytes:      0,
		ChecksumSha256: checksumC,
		CreatedAt:      timestamppb.New(createdAt),
		UpdatedAt:      timestamppb.New(createdAt),
	}

	curr := &filev1.FileMetadata{
		Uuid:           "01a2a3e8-7df8-7726-b833-4bbc170db241",
		Name:           "README.md",
		ContentType:    "text/markdown",
		SizeBytes:      13,
		ChecksumSha256: checksumA,
		CreatedAt:      timestamppb.New(createdAt),
		UpdatedAt:      timestamppb.New(createdAt),
	}

	updated := &filev1.FileMetadata{
		Uuid:           "01a2a3e8-7df8-7726-b833-4bbc170db241",
		Name:           "README.md",
		ContentType:    "text/markdown",
		SizeBytes:      20,
		ChecksumSha256: checksumB,
		CreatedAt:      timestamppb.New(createdAt),
		UpdatedAt:      timestamppb.New(updatedAt),
	}

	newFileCalls := []spyUploadFileRecvCall{
		{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13}}}},
		{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: []byte("Hello, ")}}}},
		{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 7, Data: []byte("World!")}}}},
		{OutError: io.EOF},
	}

	existingFileCalls := []spyUploadFileRecvCall{
		{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 20, FileUuid: "01a2a3e8-7df8-7726-b833-4bbc170db241", LastSyncedChecksumSha256: checksumA}}}},
		{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: []byte("Welcome back, World!")}}}},
		{OutError: io.EOF},
	}

	tests := []struct {
		name          string
		s             *fileService
		stream        *spyUploadFileStream
		expectedResp  *filev1.UploadFileResponse // Includes the response whose SendAndClose fails
		expectedError string
	}{
		{
			name: "NoMessage",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutError: io.EOF},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = invalid upload: no message received",
		},
		{
			name: "RecvError_BeforeMetadata",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutError: errors.New("stream reset")},
				},
			},
			expectedError: "stream reset",
		},
		{
			name: "RecvError_AfterFirstChunk",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13}}}},
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: []byte("Hello")}}}},
					{OutError: errors.New("stream reset")},
				},
			},
			expectedError: "stream reset",
		},
		{
			name: "FirstMessageNotMetadata",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: []byte("Hello, World!")}}}},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = invalid upload: first message must carry metadata",
		},
		{
			name: "SizeTooLarge",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: maxUploadSize + 1}}}},
				},
			},
			expectedError: "rpc error: code = ResourceExhausted desc = file too large: exceeds the 1048576 bytes limit",
		},
		{
			name: "SubsequentMessageNotChunk",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13}}}},
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13}}}},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = invalid upload: subsequent messages must carry a chunk",
		},
		{
			name: "UnexpectedChunkOffset",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13}}}},
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: []byte("Hello, ")}}}},
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 8, Data: []byte("World!")}}}},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = invalid upload: expected chunk at offset 7",
		},
		{
			name: "ContentLargerThanSize",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 12}}}},
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: []byte("Hello, ")}}}},
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 7, Data: []byte("World!")}}}},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = invalid upload: content exceeds the declared size of 12 bytes",
		},
		{
			name: "ContentSmallerThanSize",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 14}}}},
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: []byte("Hello, World!")}}}},
					{OutError: io.EOF},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = invalid upload: did not receive the declared size of 14 bytes",
		},
		{
			name: "InvalidFileUUID",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13, FileUuid: "not-a-uuid"}}}},
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: []byte("Hello, World!")}}}},
					{OutError: io.EOF},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = UploadFileMetadata file_uuid is invalid: invalid uuid",
		},
		{
			name: "NewFile_CreateMetadataError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					CreateCalls: []SpyMetadataClient_CreateCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: newFileCalls,
			},
			expectedError: "cannot upload file: connection reset by peer",
		},
		{
			name: "NewFile_InvalidMetadataUUID",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					CreateCalls: []SpyMetadataClient_CreateCall{
						{OutFileMetadata: &filev1.FileMetadata{Uuid: "not-a-uuid"}},
					},
				},
				contentClient: &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: newFileCalls,
			},
			expectedError: "cannot upload file: FileMetadata uuid is invalid: invalid uuid",
		},
		{
			name: "NewFile_PutContentError_DeleteMetadataSuccess",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					CreateCalls: []SpyMetadataClient_CreateCall{
						{OutFileMetadata: created},
					},
					DeleteCalls: []SpyMetadataClient_DeleteCall{
						{OutError: nil},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("service unavailable")},
					},
				},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: newFileCalls,
			},
			expectedError: "cannot upload file: service unavailable",
		},
		{
			name: "NewFile_PutContentError_DeleteMetadataError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					CreateCalls: []SpyMetadataClient_CreateCall{
						{OutFileMetadata: created},
					},
					DeleteCalls: []SpyMetadataClient_DeleteCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("service unavailable")},
					},
				},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: newFileCalls,
			},
			expectedError: "cannot upload file: service unavailable\nconnection reset by peer",
		},
		{
			name: "NewFile_PutContentError_ContextCanceled_DeleteMetadataSuccess",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					CreateCalls: []SpyMetadataClient_CreateCall{
						{OutFileMetadata: created},
					},
					DeleteCalls: []SpyMetadataClient_DeleteCall{
						{OutError: nil},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("request canceled")},
					},
				},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: canceled},
					},
				},
				RecvCalls: newFileCalls,
			},
			expectedError: "cannot upload file: request canceled",
		},
		{
			name: "NewFile_SendAndCloseError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					CreateCalls: []SpyMetadataClient_CreateCall{
						{OutFileMetadata: created},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: nil},
					},
				},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: newFileCalls,
				SendAndCloseCalls: []spyUploadFileSendAndCloseCall{
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedResp:  &filev1.UploadFileResponse{Metadata: created},
			expectedError: "transport is closing",
		},
		{
			name: "NewFile_Success",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					CreateCalls: []SpyMetadataClient_CreateCall{
						{OutFileMetadata: created},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: nil},
					},
				},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: newFileCalls,
				SendAndCloseCalls: []spyUploadFileSendAndCloseCall{
					{OutError: nil},
				},
			},
			expectedResp: &filev1.UploadFileResponse{Metadata: created},
		},
		{
			name: "NewFile_Success_EmptyFile",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					CreateCalls: []SpyMetadataClient_CreateCall{
						{OutFileMetadata: empty},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: nil},
					},
				},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{Data: &filev1.UploadFileRequest_Metadata{Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 0}}}},
					{OutError: io.EOF},
				},
				SendAndCloseCalls: []spyUploadFileSendAndCloseCall{
					{OutError: nil},
				},
			},
			expectedResp: &filev1.UploadFileResponse{Metadata: empty},
		},
		{
			name: "ExistingFile_GetMetadataError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: existingFileCalls,
			},
			expectedError: "cannot upload file: connection reset by peer",
		},
		{
			name: "ExistingFile_NotFound",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutError: fmt.Errorf("cannot access metadata: %w", pg.ErrNotFound)},
					},
				},
				contentClient: &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: existingFileCalls,
			},
			expectedError: "rpc error: code = NotFound desc = file not found: 01a2a3e8-7df8-7726-b833-4bbc170db241",
		},
		{
			name: "ExistingFile_ServerChanged",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: updated},
					},
				},
				contentClient: &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: existingFileCalls,
			},
			expectedError: "rpc error: code = Aborted desc = file changed since last sync: 01a2a3e8-7df8-7726-b833-4bbc170db241",
		},
		{
			name: "ExistingFile_UpdateMetadataError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataClient_UpdateCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: existingFileCalls,
			},
			expectedError: "cannot upload file: connection reset by peer",
		},
		{
			name: "ExistingFile_ConcurrentChange",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataClient_UpdateCall{
						{OutError: fmt.Errorf("cannot access metadata: %w", pg.ErrNotFound)},
					},
				},
				contentClient: &SpyContentClient{},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: existingFileCalls,
			},
			expectedError: "rpc error: code = Aborted desc = file changed since last sync: 01a2a3e8-7df8-7726-b833-4bbc170db241",
		},
		{
			name: "ExistingFile_PutContentError_UpdateMetadataSuccess",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataClient_UpdateCall{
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
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: existingFileCalls,
			},
			expectedError: "cannot upload file: service unavailable",
		},
		{
			name: "ExistingFile_PutContentError_UpdateMetadataError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataClient_UpdateCall{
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
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: existingFileCalls,
			},
			expectedError: "cannot upload file: service unavailable\nconnection reset by peer",
		},
		{
			name: "ExistingFile_PutContentError_ContextCanceled_UpdateMetadataSuccess",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataClient_UpdateCall{
						{OutFileMetadata: updated},
						{OutFileMetadata: curr},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: errors.New("request canceled")},
					},
				},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: canceled},
					},
				},
				RecvCalls: existingFileCalls,
			},
			expectedError: "cannot upload file: request canceled",
		},
		{
			name: "ExistingFile_SendAndCloseError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataClient_UpdateCall{
						{OutFileMetadata: updated},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: nil},
					},
				},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: existingFileCalls,
				SendAndCloseCalls: []spyUploadFileSendAndCloseCall{
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedResp:  &filev1.UploadFileResponse{Metadata: updated},
			expectedError: "transport is closing",
		},
		{
			name: "ExistingFile_Success",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: curr},
					},
					UpdateCalls: []SpyMetadataClient_UpdateCall{
						{OutFileMetadata: updated},
					},
				},
				contentClient: &SpyContentClient{
					PutCalls: []SpyContentClient_PutCall{
						{OutError: nil},
					},
				},
			},
			stream: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: existingFileCalls,
				SendAndCloseCalls: []spyUploadFileSendAndCloseCall{
					{OutError: nil},
				},
			},
			expectedResp: &filev1.UploadFileResponse{Metadata: updated},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.s.UploadFile(tc.stream)

			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}

			if tc.expectedResp == nil {
				assert.Zero(t, tc.stream.SendAndCloseIndex)
			} else if assert.Equal(t, 1, tc.stream.SendAndCloseIndex) {
				assert.Equal(t, tc.expectedResp, tc.stream.SendAndCloseCalls[0].InRes)
			}
		})
	}
}

func TestFileService_DownloadFile(t *testing.T) {
	ctx := context.Background()
	id := "01a2a513-9e0d-71be-a7b3-5a21531ff4c8"

	meta := &filev1.FileMetadata{
		Uuid:           id,
		Name:           "README.md",
		ContentType:    "text/markdown",
		SizeBytes:      13,
		ChecksumSha256: checksumA,
		CreatedAt:      timestamppb.New(createdAt),
		UpdatedAt:      timestamppb.New(updatedAt),
	}

	largeContent := bytes.Repeat([]byte("a"), 1.5*downloadChunkSize)
	largeMeta := &filev1.FileMetadata{
		Uuid:           id,
		Name:           "README.md",
		ContentType:    "text/markdown",
		SizeBytes:      int64(len(largeContent)),
		ChecksumSha256: checksumB,
		CreatedAt:      timestamppb.New(createdAt),
		UpdatedAt:      timestamppb.New(updatedAt),
	}

	emptyMeta := &filev1.FileMetadata{
		Uuid:           id,
		Name:           "README.md",
		ContentType:    "text/markdown",
		SizeBytes:      0,
		ChecksumSha256: checksumC,
		CreatedAt:      timestamppb.New(createdAt),
		UpdatedAt:      timestamppb.New(updatedAt),
	}

	tests := []struct {
		name          string
		s             *fileService
		req           *filev1.DownloadFileRequest
		stream        *spyDownloadFileStream
		expectedResps []*filev1.DownloadFileResponse // Includes the response whose Send fails
		expectedError string
	}{
		{
			name: "NilRequest",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			req:           nil,
			stream:        &spyDownloadFileStream{},
			expectedError: "rpc error: code = InvalidArgument desc = DownloadFileRequest cannot be nil",
		},
		{
			name: "InvalidRequest",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
				contentClient:  &SpyContentClient{},
			},
			req:           &filev1.DownloadFileRequest{FileUuid: "not-a-uuid"},
			stream:        &spyDownloadFileStream{},
			expectedError: "rpc error: code = InvalidArgument desc = DownloadFileRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "GetMetadataError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
				contentClient: &SpyContentClient{},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "cannot download file: connection reset by peer",
		},
		{
			name: "NotFound",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutError: fmt.Errorf("cannot get metadata: %w", pg.ErrNotFound)},
					},
				},
				contentClient: &SpyContentClient{},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "rpc error: code = NotFound desc = file not found: 01a2a513-9e0d-71be-a7b3-5a21531ff4c8",
		},
		{
			name: "GetContentError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutError: errors.New("service unavailable")},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "cannot download file: service unavailable",
		},
		{
			name: "ReadContentError_FirstChunk",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(iotest.ErrReader(errors.New("stream reset")))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendCalls: []spyDownloadFileSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.DownloadFileResponse{
				{Data: &filev1.DownloadFileResponse_Metadata{Metadata: meta}},
			},
			expectedError: "cannot download file: cannot read file content 01a2a513-9e0d-71be-a7b3-5a21531ff4c8: stream reset",
		},
		{
			name: "ReadContentError_SecondChunk",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: largeMeta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(io.MultiReader(
							bytes.NewReader(largeContent[:downloadChunkSize]),
							iotest.ErrReader(errors.New("stream reset")),
						))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendCalls: []spyDownloadFileSendCall{
					{OutError: nil},
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.DownloadFileResponse{
				{Data: &filev1.DownloadFileResponse_Metadata{Metadata: largeMeta}},
				{Data: &filev1.DownloadFileResponse_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: largeContent[:downloadChunkSize]}}},
			},
			expectedError: "cannot download file: cannot read file content 01a2a513-9e0d-71be-a7b3-5a21531ff4c8: stream reset",
		},
		{
			name: "ContentSmallerThanSize",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(strings.NewReader("Hello"))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendCalls: []spyDownloadFileSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.DownloadFileResponse{
				{Data: &filev1.DownloadFileResponse_Metadata{Metadata: meta}},
			},
			expectedError: "cannot download file: cannot read file content 01a2a513-9e0d-71be-a7b3-5a21531ff4c8: unexpected EOF",
		},
		{
			name: "SendError_Metadata",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(strings.NewReader("Hello, World!"))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendCalls: []spyDownloadFileSendCall{
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedResps: []*filev1.DownloadFileResponse{
				{Data: &filev1.DownloadFileResponse_Metadata{Metadata: meta}},
			},
			expectedError: "transport is closing",
		},
		{
			name: "SendError_FirstChunk",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: largeMeta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(bytes.NewReader(largeContent))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendCalls: []spyDownloadFileSendCall{
					{OutError: nil},
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedResps: []*filev1.DownloadFileResponse{
				{Data: &filev1.DownloadFileResponse_Metadata{Metadata: largeMeta}},
				{Data: &filev1.DownloadFileResponse_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: largeContent[:downloadChunkSize]}}},
			},
			expectedError: "transport is closing",
		},
		{
			name: "Success",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(strings.NewReader("Hello, World!"))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendCalls: []spyDownloadFileSendCall{
					{OutError: nil},
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.DownloadFileResponse{
				{Data: &filev1.DownloadFileResponse_Metadata{Metadata: meta}},
				{Data: &filev1.DownloadFileResponse_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: []byte("Hello, World!")}}},
			},
		},
		{
			name: "Success_MultipleChunks",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: largeMeta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(bytes.NewReader(largeContent))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendCalls: []spyDownloadFileSendCall{
					{OutError: nil},
					{OutError: nil},
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.DownloadFileResponse{
				{Data: &filev1.DownloadFileResponse_Metadata{Metadata: largeMeta}},
				{Data: &filev1.DownloadFileResponse_Chunk{Chunk: &filev1.FileChunk{Offset: 0, Data: largeContent[:downloadChunkSize]}}},
				{Data: &filev1.DownloadFileResponse_Chunk{Chunk: &filev1.FileChunk{Offset: downloadChunkSize, Data: largeContent[downloadChunkSize:]}}},
			},
		},
		{
			name: "Success_EmptyFile",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: emptyMeta},
					},
				},
				contentClient: &SpyContentClient{
					GetCalls: []SpyContentClient_GetCall{
						{OutReadCloser: io.NopCloser(strings.NewReader(""))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: id},
			stream: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendCalls: []spyDownloadFileSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.DownloadFileResponse{
				{Data: &filev1.DownloadFileResponse_Metadata{Metadata: emptyMeta}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.s.DownloadFile(tc.req, tc.stream)

			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}

			var resps []*filev1.DownloadFileResponse
			for _, call := range tc.stream.SendCalls {
				resps = append(resps, call.InRes)
			}

			assert.Equal(t, tc.expectedResps, resps)
		})
	}
}

func TestFileService_SyncFiles(t *testing.T) {
	ctx := context.Background()

	id1 := "01a2a569-56f1-7400-b39a-420d61775619"
	id2 := "01a2a569-5ada-74b8-926d-a33a2f09ddb4"
	id3 := "01a2a569-62aa-7e2d-a428-c6aa13047132"

	// The server's copy of every file has checksumA.
	meta1 := &filev1.FileMetadata{
		Uuid:           id1,
		Name:           "README.md",
		ContentType:    "text/markdown",
		SizeBytes:      4096,
		ChecksumSha256: checksumA,
		CreatedAt:      timestamppb.New(createdAt),
		UpdatedAt:      timestamppb.New(updatedAt),
	}

	meta2 := &filev1.FileMetadata{
		Uuid:           id2,
		Name:           "README.md",
		ContentType:    "text/markdown",
		SizeBytes:      4096,
		ChecksumSha256: checksumA,
		CreatedAt:      timestamppb.New(createdAt),
		UpdatedAt:      timestamppb.New(updatedAt),
	}

	tests := []struct {
		name          string
		s             *fileService
		stream        *spySyncFilesStream
		expectedResps []*filev1.SyncFilesResponse // Includes the response whose Send fails
		expectedError string
	}{
		{
			name: "NoRequests",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
			},
			stream: &spySyncFilesStream{
				RecvCalls: []spySyncFilesRecvCall{
					{OutError: io.EOF},
				},
			},
		},
		{
			name: "RecvError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
			},
			stream: &spySyncFilesStream{
				RecvCalls: []spySyncFilesRecvCall{
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedError: "transport is closing",
		},
		{
			name: "NilRequest",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
			},
			stream: &spySyncFilesStream{
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: nil},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = SyncFilesRequest cannot be nil",
		},
		{
			name: "InvalidRequest",
			s: &fileService{
				metadataClient: &SpyMetadataClient{},
			},
			stream: &spySyncFilesStream{
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: "not-a-uuid"}},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = SyncFilesRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "GetMetadataError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
				},
			},
			expectedError: "cannot sync file: connection reset by peer",
		},
		{
			name: "SendError",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
			},
			expectedError: "transport is closing",
		},
		{
			name: "RecvError_MidStream",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
					{OutError: errors.New("transport is closing")},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
			},
			expectedError: "transport is closing",
		},
		{
			name: "InvalidRequest_MidStream",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
					{OutReq: &filev1.SyncFilesRequest{FileUuid: "not-a-uuid"}},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
			},
			expectedError: "rpc error: code = InvalidArgument desc = SyncFilesRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "GetMetadataError_MidStream",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id2, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
			},
			expectedError: "cannot sync file: connection reset by peer",
		},
		{
			name: "SendError_MidStream",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
						{OutFileMetadata: meta2},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id2, LastSyncedChecksumSha256: checksumB, CurrentChecksumSha256: checksumC}},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
				{FileUuid: id2, Action: filev1.SyncFilesResponse_ACTION_CONFLICT},
			},
			expectedError: "transport is closing",
		},
		{
			name: "Success_NotFound",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutError: fmt.Errorf("cannot get metadata: %w", pg.ErrNotFound)},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumA}},
					{OutError: io.EOF},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_DELETE},
			},
		},
		{
			name: "Success_NotFound_ClientChanged",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutError: fmt.Errorf("cannot get metadata: %w", pg.ErrNotFound)},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
					{OutError: io.EOF},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_CONFLICT},
			},
		},
		{
			name: "Success_BothSidesUnchanged",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumA}},
					{OutError: io.EOF},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_OK},
			},
		},
		{
			name: "Success_SameChangeOnBothSides",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumB, CurrentChecksumSha256: checksumA}},
					{OutError: io.EOF},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_OK},
			},
		},
		{
			name: "Success_ClientChanged",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
					{OutError: io.EOF},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
			},
		},
		{
			name: "Success_ServerChanged",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumB, CurrentChecksumSha256: checksumB}},
					{OutError: io.EOF},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_DOWNLOAD},
			},
		},
		{
			name: "Success_BothChanged",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumB, CurrentChecksumSha256: checksumC}},
					{OutError: io.EOF},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_CONFLICT},
			},
		},
		{
			name: "Success_MultipleFiles",
			s: &fileService{
				metadataClient: &SpyMetadataClient{
					GetCalls: []SpyMetadataClient_GetCall{
						{OutFileMetadata: meta1},
						{OutFileMetadata: meta2},
						{OutError: fmt.Errorf("cannot get metadata: %w", pg.ErrNotFound)},
					},
				},
			},
			stream: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
						{OutContext: ctx},
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id1, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumB}},
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id2, LastSyncedChecksumSha256: checksumB, CurrentChecksumSha256: checksumB}},
					{OutReq: &filev1.SyncFilesRequest{FileUuid: id3, LastSyncedChecksumSha256: checksumA, CurrentChecksumSha256: checksumA}},
					{OutError: io.EOF},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
					{OutError: nil},
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: id1, Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
				{FileUuid: id2, Action: filev1.SyncFilesResponse_ACTION_DOWNLOAD},
				{FileUuid: id3, Action: filev1.SyncFilesResponse_ACTION_DELETE},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.s.SyncFiles(tc.stream)

			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}

			var resps []*filev1.SyncFilesResponse
			for _, call := range tc.stream.SendCalls {
				resps = append(resps, call.InRes)
			}

			assert.Equal(t, tc.expectedResps, resps)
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
	createdAt = time.Date(2026, time.December, 26, 9, 40, 28, 0, time.UTC)
	updatedAt = time.Date(2026, time.December, 27, 15, 37, 42, 0, time.UTC)
)

type (
	spyUploadFileStream           = grpctest.SpyClientStreamingServer[filev1.UploadFileRequest, filev1.UploadFileResponse]
	spyUploadFileRecvCall         = grpctest.SpyClientStreamingServer_RecvCall[filev1.UploadFileRequest]
	spyUploadFileSendAndCloseCall = grpctest.SpyClientStreamingServer_SendAndCloseCall[filev1.UploadFileResponse]

	spyDownloadFileStream   = grpctest.SpyServerStreamingServer[filev1.DownloadFileResponse]
	spyDownloadFileSendCall = grpctest.SpyServerStreamingServer_SendCall[filev1.DownloadFileResponse]

	spySyncFilesStream   = grpctest.SpyBidiStreamingServer[filev1.SyncFilesRequest, filev1.SyncFilesResponse]
	spySyncFilesRecvCall = grpctest.SpyBidiStreamingServer_RecvCall[filev1.SyncFilesRequest]
	spySyncFilesSendCall = grpctest.SpyBidiStreamingServer_SendCall[filev1.SyncFilesResponse]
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
	SpyMetadataClient struct {
		SpyClient

		CreateIndex int
		CreateCalls []SpyMetadataClient_CreateCall

		GetIndex int
		GetCalls []SpyMetadataClient_GetCall

		ListIndex int
		ListCalls []SpyMetadataClient_ListCall

		UpdateIndex int
		UpdateCalls []SpyMetadataClient_UpdateCall

		DeleteIndex int
		DeleteCalls []SpyMetadataClient_DeleteCall
	}

	SpyMetadataClient_CreateCall struct {
		InCtx           context.Context
		InInput         *client.FileMetadataInput
		OutFileMetadata *filev1.FileMetadata
		OutError        error
	}

	SpyMetadataClient_GetCall struct {
		InCtx           context.Context
		InID            uuid.UUID
		OutFileMetadata *filev1.FileMetadata
		OutError        error
	}

	SpyMetadataClient_ListCall struct {
		InCtx           context.Context
		InOpts          pg.PageOptions
		OutFileMetadata []*filev1.FileMetadata
		OutError        error
	}

	SpyMetadataClient_UpdateCall struct {
		InCtx              context.Context
		InID               uuid.UUID
		InExpectedChecksum string
		InInput            *client.FileMetadataInput
		OutFileMetadata    *filev1.FileMetadata
		OutError           error
	}

	SpyMetadataClient_DeleteCall struct {
		InCtx    context.Context
		InID     uuid.UUID
		OutError error
	}
)

func (s *SpyMetadataClient) Create(ctx context.Context, input *client.FileMetadataInput) (*filev1.FileMetadata, error) {
	if s.CreateIndex >= len(s.CreateCalls) {
		panic("Create called more times than expected")
	}

	i := s.CreateIndex
	s.CreateIndex++

	s.CreateCalls[i].InCtx = ctx
	s.CreateCalls[i].InInput = input

	return s.CreateCalls[i].OutFileMetadata, s.CreateCalls[i].OutError
}

func (s *SpyMetadataClient) Get(ctx context.Context, id uuid.UUID) (*filev1.FileMetadata, error) {
	if s.GetIndex >= len(s.GetCalls) {
		panic("Get called more times than expected")
	}

	i := s.GetIndex
	s.GetIndex++

	s.GetCalls[i].InCtx = ctx
	s.GetCalls[i].InID = id

	return s.GetCalls[i].OutFileMetadata, s.GetCalls[i].OutError
}

func (s *SpyMetadataClient) List(ctx context.Context, opts pg.PageOptions) ([]*filev1.FileMetadata, error) {
	if s.ListIndex >= len(s.ListCalls) {
		panic("List called more times than expected")
	}

	i := s.ListIndex
	s.ListIndex++

	s.ListCalls[i].InCtx = ctx
	s.ListCalls[i].InOpts = opts

	return s.ListCalls[i].OutFileMetadata, s.ListCalls[i].OutError
}

func (s *SpyMetadataClient) Update(ctx context.Context, id uuid.UUID, expectedChecksum string, input *client.FileMetadataInput) (*filev1.FileMetadata, error) {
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

func (s *SpyMetadataClient) Delete(ctx context.Context, id uuid.UUID) error {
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
