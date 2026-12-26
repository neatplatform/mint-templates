package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"

	"github.com/neatplatform/mint/grpctest"
	"google.golang.org/protobuf/types/known/timestamppb"

	filev1 "grpc-service-layered/gen/file/v1"
	filecontroller "grpc-service-layered/internal/controller/file"
	filemodel "grpc-service-layered/internal/model/file"
)

func TestNew(t *testing.T) {
	t.Run("OK", func(t *testing.T) {
		fileController := &SpyFileController{}

		h := New(fileController)

		assert.IsType(t, &handler{}, h)

		hdlr, ok := h.(*handler)
		assert.True(t, ok)
		assert.Same(t, fileController, hdlr.fileController)
	})
}

func TestHandler_GetFileMetadata(t *testing.T) {
	tests := []struct {
		name          string
		h             *handler
		ctx           context.Context
		req           *filev1.GetFileMetadataRequest
		expectedResp  *filev1.GetFileMetadataResponse
		expectedError string
	}{
		{
			name: "InvalidRequest",
			h: &handler{
				fileController: &SpyFileController{},
			},
			ctx:           context.Background(),
			req:           &filev1.GetFileMetadataRequest{FileUuid: "not-a-uuid"},
			expectedError: "rpc error: code = InvalidArgument desc = GetFileMetadataRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "NotFound",
			h: &handler{
				fileController: &SpyFileController{
					GetFileMetadataCalls: []GetFileMetadataCall{
						{OutError: fmt.Errorf("%w: 01a2a405-b06a-75ef-88c9-ebdca61c8104", filecontroller.ErrNotFound)},
					},
				},
			},
			ctx:           context.Background(),
			req:           &filev1.GetFileMetadataRequest{FileUuid: "01a2a405-b06a-75ef-88c9-ebdca61c8104"},
			expectedError: "rpc error: code = NotFound desc = file not found: 01a2a405-b06a-75ef-88c9-ebdca61c8104",
		},
		{
			name: "ControllerError",
			h: &handler{
				fileController: &SpyFileController{
					GetFileMetadataCalls: []GetFileMetadataCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			ctx:           context.Background(),
			req:           &filev1.GetFileMetadataRequest{FileUuid: "01a2a406-6820-7439-9168-220289aadfa6"},
			expectedError: "cannot get file metadata: connection reset by peer",
		},
		{
			name: "InvalidResponse",
			h: &handler{
				fileController: &SpyFileController{
					GetFileMetadataCalls: []GetFileMetadataCall{
						{OutResp: &filemodel.GetFileMetadataResponse{}},
					},
				},
			},
			ctx:           context.Background(),
			req:           &filev1.GetFileMetadataRequest{FileUuid: "01a2a406-8e3c-7b3b-b74b-d2ed66470085"},
			expectedError: "cannot convert file metadata response: FileMetadata UUID is required",
		},
		{
			name: "Success",
			h: &handler{
				fileController: &SpyFileController{
					GetFileMetadataCalls: []GetFileMetadataCall{
						{
							OutResp: &filemodel.GetFileMetadataResponse{
								Metadata: filemodel.FileMetadata{
									UUID:        uuid.MustParse("01a2a406-cc3a-775c-b2d5-fa999442bae6"),
									Name:        "README.md",
									ContentType: "text/markdown",
									Size:        4096,
									Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
									CreatedAt:   createdAt,
									UpdatedAt:   updatedAt,
								},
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
			resp, err := tc.h.GetFileMetadata(tc.ctx, tc.req)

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

func TestHandler_UploadFile(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name          string
		h             *handler
		s             *spyUploadFileStream
		expectedResp  *filev1.UploadFileResponse
		expectedError string
	}{
		{
			name: "NotFound",
			h: &handler{
				fileController: &SpyFileController{
					UploadFileCalls: []UploadFileCall{
						{OutError: fmt.Errorf("%w: 01a2a4db-c51a-7137-ba0c-89e07e44e7c9", filecontroller.ErrNotFound)},
					},
				},
			},
			s: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "rpc error: code = NotFound desc = file not found: 01a2a4db-c51a-7137-ba0c-89e07e44e7c9",
		},
		{
			name: "InvalidUpload",
			h: &handler{
				fileController: &SpyFileController{
					UploadFileCalls: []UploadFileCall{
						{OutError: fmt.Errorf("%w: first message must carry metadata", filecontroller.ErrInvalidUpload)},
					},
				},
			},
			s: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = invalid upload: first message must carry metadata",
		},
		{
			name: "FileTooLarge",
			h: &handler{
				fileController: &SpyFileController{
					UploadFileCalls: []UploadFileCall{
						{OutError: fmt.Errorf("%w: exceeds 104857600 bytes", filecontroller.ErrFileTooLarge)},
					},
				},
			},
			s: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "rpc error: code = ResourceExhausted desc = file too large: exceeds 104857600 bytes",
		},
		{
			name: "Conflict",
			h: &handler{
				fileController: &SpyFileController{
					UploadFileCalls: []UploadFileCall{
						{OutError: fmt.Errorf("%w: 01a2a4db-f4e0-71ce-b698-9e67cfbbe7c4", filecontroller.ErrConflict)},
					},
				},
			},
			s: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "rpc error: code = Aborted desc = file changed since last sync: 01a2a4db-f4e0-71ce-b698-9e67cfbbe7c4",
		},
		{
			name: "ControllerError",
			h: &handler{
				fileController: &SpyFileController{
					UploadFileCalls: []UploadFileCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			s: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "cannot upload file: connection reset by peer",
		},
		{
			name: "InvalidResponse",
			h: &handler{
				fileController: &SpyFileController{
					UploadFileCalls: []UploadFileCall{
						{OutResp: &filemodel.UploadFileResponse{}},
					},
				},
			},
			s: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "cannot convert upload response: FileMetadata UUID is required",
		},
		{
			name: "SendAndCloseError",
			h: &handler{
				fileController: &SpyFileController{
					UploadFileCalls: []UploadFileCall{
						{
							OutResp: &filemodel.UploadFileResponse{
								Metadata: filemodel.FileMetadata{
									UUID:        uuid.MustParse("01a2a4dc-6a68-7004-a9e9-c394ca5ae0b9"),
									Name:        "README.md",
									ContentType: "text/markdown",
									Size:        4096,
									Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
									CreatedAt:   createdAt,
									UpdatedAt:   updatedAt,
								},
							},
						},
					},
				},
			},
			s: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendAndCloseCalls: []spyUploadFileSendAndCloseCall{
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedResp: &filev1.UploadFileResponse{
				Metadata: &filev1.FileMetadata{
					Uuid:           "01a2a4dc-6a68-7004-a9e9-c394ca5ae0b9",
					Name:           "README.md",
					ContentType:    "text/markdown",
					SizeBytes:      4096,
					ChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:      timestamppb.New(createdAt),
					UpdatedAt:      timestamppb.New(updatedAt),
				},
			},
			expectedError: "transport is closing",
		},
		{
			name: "Success",
			h: &handler{
				fileController: &SpyFileController{
					UploadFileCalls: []UploadFileCall{
						{
							OutResp: &filemodel.UploadFileResponse{
								Metadata: filemodel.FileMetadata{
									UUID:        uuid.MustParse("01a2a4dd-094e-773f-bb72-b8f9ad6c901b"),
									Name:        "README.md",
									ContentType: "text/markdown",
									Size:        4096,
									Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
									CreatedAt:   createdAt,
									UpdatedAt:   updatedAt,
								},
							},
						},
					},
				},
			},
			s: &spyUploadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				SendAndCloseCalls: []spyUploadFileSendAndCloseCall{
					{OutError: nil},
				},
			},
			expectedResp: &filev1.UploadFileResponse{
				Metadata: &filev1.FileMetadata{
					Uuid:           "01a2a4dd-094e-773f-bb72-b8f9ad6c901b",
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
			err := tc.h.UploadFile(tc.s)

			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}

			if tc.expectedResp == nil {
				assert.Zero(t, tc.s.SendAndCloseIndex)
			} else {
				assert.Equal(t, 1, tc.s.SendAndCloseIndex)
				assert.Equal(t, tc.expectedResp, tc.s.SendAndCloseCalls[0].InRes)
			}
		})
	}
}

func TestUploadRequestIter(t *testing.T) {
	tests := []struct {
		name          string
		s             *spyUploadFileStream
		stopAfter     int // Stop consuming after this many requests (zero means consume all)
		expectedReqs  []*filemodel.UploadFileRequest
		expectedError string
	}{
		{
			name: "EmptyStream",
			s: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutError: io.EOF},
				},
			},
			expectedReqs: nil,
		},
		{
			name: "RecvError",
			s: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutError: errors.New("connection reset by peer")},
				},
			},
			expectedError: "connection reset by peer",
		},
		{
			name: "InvalidRequest",
			s: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{OutReq: &filev1.UploadFileRequest{}},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = UploadFileRequest must have either metadata or chunk set",
		},
		{
			name: "InvalidMetadata",
			s: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Metadata{
								Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown"},
							},
						},
					},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = UploadFileMetadata size_bytes must be greater than zero",
		},
		{
			name: "InvalidChunk",
			s: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Metadata{
								Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13},
							},
						},
					},
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Chunk{
								Chunk: &filev1.FileChunk{Data: nil, Offset: 0},
							},
						},
					},
				},
			},
			expectedReqs: []*filemodel.UploadFileRequest{
				{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
			},
			expectedError: "rpc error: code = InvalidArgument desc = FileChunk data cannot be empty",
		},
		{
			name: "RecvError_MidStream",
			s: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Metadata{
								Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13},
							},
						},
					},
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Chunk{
								Chunk: &filev1.FileChunk{Data: []byte("Hello"), Offset: 0},
							},
						},
					},
					{
						OutError: errors.New("stream terminated"),
					},
				},
			},
			expectedReqs: []*filemodel.UploadFileRequest{
				{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
				{Chunk: &filemodel.FileChunk{Data: []byte("Hello"), Offset: 0}},
			},
			expectedError: "stream terminated",
		},
		{
			name: "ConsumerStopsEarly",
			s: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Metadata{
								Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13},
							},
						},
					},
				},
			},
			stopAfter: 1,
			expectedReqs: []*filemodel.UploadFileRequest{
				{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
			},
		},
		{
			name: "Success_NewFile",
			s: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Metadata{
								Metadata: &filev1.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", SizeBytes: 13},
							},
						},
					},
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Chunk{
								Chunk: &filev1.FileChunk{Data: []byte("Hello"), Offset: 0},
							},
						},
					},
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Chunk{
								Chunk: &filev1.FileChunk{Data: []byte(", World!"), Offset: 5},
							},
						},
					},
					{OutError: io.EOF},
				},
			},
			expectedReqs: []*filemodel.UploadFileRequest{
				{Metadata: &filemodel.UploadFileMetadata{Name: "README.md", ContentType: "text/markdown", Size: 13}},
				{Chunk: &filemodel.FileChunk{Data: []byte("Hello"), Offset: 0}},
				{Chunk: &filemodel.FileChunk{Data: []byte(", World!"), Offset: 5}},
			},
		},
		{
			name: "Success_ExistingFile",
			s: &spyUploadFileStream{
				RecvCalls: []spyUploadFileRecvCall{
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Metadata{
								Metadata: &filev1.UploadFileMetadata{
									Name:                     "README.md",
									ContentType:              "text/markdown",
									SizeBytes:                8,
									FileUuid:                 "01a2a407-c3d4-7e5f-a061-728394a5b6c7",
									LastSyncedChecksumSha256: "E3B0C44298FC1C149AFBF4C8996FB92427AE41E4649B934CA495991B7852B855",
								},
							},
						},
					},
					{
						OutReq: &filev1.UploadFileRequest{
							Data: &filev1.UploadFileRequest_Chunk{
								Chunk: &filev1.FileChunk{Data: []byte("Welcome!"), Offset: 0},
							},
						},
					},
					{
						OutError: io.EOF,
					},
				},
			},
			expectedReqs: []*filemodel.UploadFileRequest{
				{
					Metadata: &filemodel.UploadFileMetadata{
						Name:               "README.md",
						ContentType:        "text/markdown",
						Size:               8,
						UUID:               uuid.MustParse("01a2a407-c3d4-7e5f-a061-728394a5b6c7"),
						LastSyncedChecksum: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					},
				},
				{
					Chunk: &filemodel.FileChunk{Data: []byte("Welcome!"), Offset: 0},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var reqs []*filemodel.UploadFileRequest
			var errs []error

			for req, err := range uploadRequestIter(tc.s) {
				if err == nil {
					reqs = append(reqs, req)
				} else {
					errs = append(errs, err)
				}

				if tc.stopAfter > 0 && tc.stopAfter == len(reqs) {
					break
				}
			}

			assert.Equal(t, tc.expectedReqs, reqs)

			if tc.expectedError != "" {
				if assert.Len(t, errs, 1) {
					assert.EqualError(t, errs[0], tc.expectedError)
				}
			} else {
				assert.Empty(t, errs)
			}
		})
	}
}

func TestHandler_DownloadFile(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name          string
		h             *handler
		req           *filev1.DownloadFileRequest
		s             *spyDownloadFileStream
		expectedResps []*filev1.DownloadFileResponse // Includes the response whose Send fails
		expectedError string
	}{
		{
			name: "InvalidRequest",
			h: &handler{
				fileController: &SpyFileController{},
			},
			req:           &filev1.DownloadFileRequest{FileUuid: "not-a-uuid"},
			s:             &spyDownloadFileStream{},
			expectedError: "rpc error: code = InvalidArgument desc = DownloadFileRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "NotFound",
			h: &handler{
				fileController: &SpyFileController{
					DownloadFileCalls: []DownloadFileCall{
						{OutResps: buildDownloadResponses(fmt.Errorf("%w: 01a2a50e-3205-7b70-9e90-84282896463d", filecontroller.ErrNotFound))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: "01a2a50e-3205-7b70-9e90-84282896463d"},
			s: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "rpc error: code = NotFound desc = file not found: 01a2a50e-3205-7b70-9e90-84282896463d",
		},
		{
			name: "ControllerError",
			h: &handler{
				fileController: &SpyFileController{
					DownloadFileCalls: []DownloadFileCall{
						{OutResps: buildDownloadResponses(errors.New("connection reset by peer"))},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: "01a2a4e1-3b5c-7d2e-9f41-6a8b0c2d4e1f"},
			s: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "cannot download file: connection reset by peer",
		},
		{
			name: "InvalidMetadata",
			h: &handler{
				fileController: &SpyFileController{
					DownloadFileCalls: []DownloadFileCall{
						{
							OutResps: buildDownloadResponses(nil,
								&filemodel.DownloadFileResponse{Metadata: &filemodel.FileMetadata{}},
							),
						},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: "01a2a50b-7101-7ca7-9eb2-73344a55eefd"},
			s: &spyDownloadFileStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
			},
			expectedError: "cannot convert download response: FileMetadata UUID is required",
		},
		{
			name: "InvalidChunk",
			h: &handler{
				fileController: &SpyFileController{
					DownloadFileCalls: []DownloadFileCall{
						{
							OutResps: buildDownloadResponses(nil,
								&filemodel.DownloadFileResponse{
									Metadata: &filemodel.FileMetadata{
										UUID:        uuid.MustParse("01a2a50b-a9c5-7c35-b649-2823c7d07ffc"),
										Name:        "README.md",
										ContentType: "text/markdown",
										Size:        13,
										Checksum:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
										CreatedAt:   createdAt,
										UpdatedAt:   updatedAt,
									},
								},
								&filemodel.DownloadFileResponse{
									Chunk: &filemodel.FileChunk{Data: nil, Offset: 0},
								},
							),
						},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: "01a2a50b-a9c5-7c35-b649-2823c7d07ffc"},
			s: &spyDownloadFileStream{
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
				{
					Data: &filev1.DownloadFileResponse_Metadata{
						Metadata: &filev1.FileMetadata{
							Uuid:           "01a2a50b-a9c5-7c35-b649-2823c7d07ffc",
							Name:           "README.md",
							ContentType:    "text/markdown",
							SizeBytes:      13,
							ChecksumSha256: "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
							CreatedAt:      timestamppb.New(createdAt),
							UpdatedAt:      timestamppb.New(updatedAt),
						},
					},
				},
			},
			expectedError: "cannot convert download response: FileChunk data cannot be empty",
		},
		{
			name: "SendError",
			h: &handler{
				fileController: &SpyFileController{
					DownloadFileCalls: []DownloadFileCall{
						{
							OutResps: buildDownloadResponses(nil,
								&filemodel.DownloadFileResponse{
									Metadata: &filemodel.FileMetadata{
										UUID:        uuid.MustParse("01a2a510-0dd2-726e-944d-fea99d62cdf8"),
										Name:        "README.md",
										ContentType: "text/markdown",
										Size:        13,
										Checksum:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
										CreatedAt:   createdAt,
										UpdatedAt:   updatedAt,
									},
								},
								&filemodel.DownloadFileResponse{
									Chunk: &filemodel.FileChunk{Data: []byte("Hello"), Offset: 0},
								},
							),
						},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: "01a2a510-0dd2-726e-944d-fea99d62cdf8"},
			s: &spyDownloadFileStream{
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
				{
					Data: &filev1.DownloadFileResponse_Metadata{
						Metadata: &filev1.FileMetadata{
							Uuid:           "01a2a510-0dd2-726e-944d-fea99d62cdf8",
							Name:           "README.md",
							ContentType:    "text/markdown",
							SizeBytes:      13,
							ChecksumSha256: "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
							CreatedAt:      timestamppb.New(createdAt),
							UpdatedAt:      timestamppb.New(updatedAt),
						},
					},
				},
			},
			expectedError: "transport is closing",
		},
		{
			name: "ControllerError_MidStream",
			h: &handler{
				fileController: &SpyFileController{
					DownloadFileCalls: []DownloadFileCall{
						{
							OutResps: buildDownloadResponses(errors.New("connection reset by peer"),
								&filemodel.DownloadFileResponse{
									Metadata: &filemodel.FileMetadata{
										UUID:        uuid.MustParse("01a2a510-fc10-74cc-8dd7-78ea3cfc6d92"),
										Name:        "README.md",
										ContentType: "text/markdown",
										Size:        13,
										Checksum:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
										CreatedAt:   createdAt,
										UpdatedAt:   updatedAt,
									},
								},
								&filemodel.DownloadFileResponse{
									Chunk: &filemodel.FileChunk{Data: []byte("Hello"), Offset: 0},
								},
							),
						},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: "01a2a510-fc10-74cc-8dd7-78ea3cfc6d92"},
			s: &spyDownloadFileStream{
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
				{
					Data: &filev1.DownloadFileResponse_Metadata{
						Metadata: &filev1.FileMetadata{
							Uuid:           "01a2a510-fc10-74cc-8dd7-78ea3cfc6d92",
							Name:           "README.md",
							ContentType:    "text/markdown",
							SizeBytes:      13,
							ChecksumSha256: "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
							CreatedAt:      timestamppb.New(createdAt),
							UpdatedAt:      timestamppb.New(updatedAt),
						},
					},
				},
				{
					Data: &filev1.DownloadFileResponse_Chunk{
						Chunk: &filev1.FileChunk{Data: []byte("Hello"), Offset: 0},
					},
				},
			},
			expectedError: "cannot download file: connection reset by peer",
		},
		{
			name: "SendError_MidStream",
			h: &handler{
				fileController: &SpyFileController{
					DownloadFileCalls: []DownloadFileCall{
						{
							OutResps: buildDownloadResponses(nil,
								&filemodel.DownloadFileResponse{
									Metadata: &filemodel.FileMetadata{
										UUID:        uuid.MustParse("01a2a511-3830-7912-ae9f-a0345f76940e"),
										Name:        "README.md",
										ContentType: "text/markdown",
										Size:        13,
										Checksum:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
										CreatedAt:   createdAt,
										UpdatedAt:   updatedAt,
									},
								},
								&filemodel.DownloadFileResponse{
									Chunk: &filemodel.FileChunk{Data: []byte("Hello"), Offset: 0},
								},
								&filemodel.DownloadFileResponse{
									Chunk: &filemodel.FileChunk{Data: []byte(", World!"), Offset: 5},
								},
							),
						},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: "01a2a511-3830-7912-ae9f-a0345f76940e"},
			s: &spyDownloadFileStream{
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
				{
					Data: &filev1.DownloadFileResponse_Metadata{
						Metadata: &filev1.FileMetadata{
							Uuid:           "01a2a511-3830-7912-ae9f-a0345f76940e",
							Name:           "README.md",
							ContentType:    "text/markdown",
							SizeBytes:      13,
							ChecksumSha256: "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
							CreatedAt:      timestamppb.New(createdAt),
							UpdatedAt:      timestamppb.New(updatedAt),
						},
					},
				},
				{
					Data: &filev1.DownloadFileResponse_Chunk{
						Chunk: &filev1.FileChunk{Data: []byte("Hello"), Offset: 0},
					},
				},
			},
			expectedError: "transport is closing",
		},
		{
			name: "Success",
			h: &handler{
				fileController: &SpyFileController{
					DownloadFileCalls: []DownloadFileCall{
						{
							OutResps: buildDownloadResponses(nil,
								&filemodel.DownloadFileResponse{
									Metadata: &filemodel.FileMetadata{
										UUID:        uuid.MustParse("01a2a513-9e0d-71be-a7b3-5a21531ff4c8"),
										Name:        "README.md",
										ContentType: "text/markdown",
										Size:        13,
										Checksum:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
										CreatedAt:   createdAt,
										UpdatedAt:   updatedAt,
									},
								},
								&filemodel.DownloadFileResponse{
									Chunk: &filemodel.FileChunk{Data: []byte("Hello"), Offset: 0},
								},
								&filemodel.DownloadFileResponse{
									Chunk: &filemodel.FileChunk{Data: []byte(", World!"), Offset: 5},
								},
							),
						},
					},
				},
			},
			req: &filev1.DownloadFileRequest{FileUuid: "01a2a513-9e0d-71be-a7b3-5a21531ff4c8"},
			s: &spyDownloadFileStream{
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
				{
					Data: &filev1.DownloadFileResponse_Metadata{
						Metadata: &filev1.FileMetadata{
							Uuid:           "01a2a513-9e0d-71be-a7b3-5a21531ff4c8",
							Name:           "README.md",
							ContentType:    "text/markdown",
							SizeBytes:      13,
							ChecksumSha256: "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
							CreatedAt:      timestamppb.New(createdAt),
							UpdatedAt:      timestamppb.New(updatedAt),
						},
					},
				},
				{
					Data: &filev1.DownloadFileResponse_Chunk{
						Chunk: &filev1.FileChunk{Data: []byte("Hello"), Offset: 0},
					},
				},
				{
					Data: &filev1.DownloadFileResponse_Chunk{
						Chunk: &filev1.FileChunk{Data: []byte(", World!"), Offset: 5},
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.h.DownloadFile(tc.req, tc.s)

			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}

			var resps []*filev1.DownloadFileResponse
			for _, call := range tc.s.SendCalls {
				resps = append(resps, call.InRes)
			}

			assert.Equal(t, tc.expectedResps, resps)
		})
	}
}

func buildDownloadResponses(err error, resps ...*filemodel.DownloadFileResponse) iter.Seq2[*filemodel.DownloadFileResponse, error] {
	return func(yield func(*filemodel.DownloadFileResponse, error) bool) {
		for _, resp := range resps {
			if !yield(resp, nil) {
				return
			}
		}

		if err != nil {
			yield(nil, err)
		}
	}
}

func TestHandler_SyncFiles(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name          string
		h             *handler
		s             *spySyncFilesStream
		expectedResps []*filev1.SyncFilesResponse
		expectedError string
	}{
		{
			name: "NoRequests",
			h: &handler{
				fileController: &SpyFileController{},
			},
			s: &spySyncFilesStream{
				RecvCalls: []spySyncFilesRecvCall{
					{OutError: io.EOF},
				},
			},
		},
		{
			name: "RecvError",
			h: &handler{
				fileController: &SpyFileController{},
			},
			s: &spySyncFilesStream{
				RecvCalls: []spySyncFilesRecvCall{
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedError: "transport is closing",
		},
		{
			name: "InvalidRequest",
			h: &handler{
				fileController: &SpyFileController{},
			},
			s: &spySyncFilesStream{
				RecvCalls: []spySyncFilesRecvCall{
					{OutReq: &filev1.SyncFilesRequest{FileUuid: "not-a-uuid"}},
				},
			},
			expectedError: "rpc error: code = InvalidArgument desc = SyncFilesRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "ControllerError",
			h: &handler{
				fileController: &SpyFileController{
					SyncFilesCalls: []SyncFilesCall{
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			s: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a51b-0736-7a04-a14a-d7a99e2bdaf3",
							LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							CurrentChecksumSha256:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
						},
					},
				},
			},
			expectedError: "cannot sync file: connection reset by peer",
		},
		{
			name: "InvalidResponse",
			h: &handler{
				fileController: &SpyFileController{
					SyncFilesCalls: []SyncFilesCall{
						{OutResp: &filemodel.SyncFilesResponse{}},
					},
				},
			},
			s: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a51c-74f1-7553-bad9-ae44d31e0e3a",
							LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							CurrentChecksumSha256:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
						},
					},
				},
			},
			expectedError: "cannot convert sync response: SyncFilesResponse UUID is required",
		},
		{
			name: "SendError",
			h: &handler{
				fileController: &SpyFileController{
					SyncFilesCalls: []SyncFilesCall{
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a51c-ba45-7333-bd4e-ff49ccd74e2a"),
								Action: filemodel.SyncActionUpload,
							},
						},
					},
				},
			},
			s: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a51c-ba45-7333-bd4e-ff49ccd74e2a",
							LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							CurrentChecksumSha256:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
						},
					},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: "01a2a51c-ba45-7333-bd4e-ff49ccd74e2a", Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
			},
			expectedError: "transport is closing",
		},
		{
			name: "RecvError_MidStream",
			h: &handler{
				fileController: &SpyFileController{
					SyncFilesCalls: []SyncFilesCall{
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a563-ae64-7702-85d7-b857d8d41c9f"),
								Action: filemodel.SyncActionUpload,
							},
						},
					},
				},
			},
			s: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a563-ae64-7702-85d7-b857d8d41c9f",
							LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							CurrentChecksumSha256:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
						},
					},
					{OutError: errors.New("transport is closing")},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: "01a2a563-ae64-7702-85d7-b857d8d41c9f", Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
			},
			expectedError: "transport is closing",
		},
		{
			name: "InvalidRequest_MidStream",
			h: &handler{
				fileController: &SpyFileController{
					SyncFilesCalls: []SyncFilesCall{
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a565-0008-7666-a4f5-d09efdf14d0a"),
								Action: filemodel.SyncActionUpload,
							},
						},
					},
				},
			},
			s: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a565-0008-7666-a4f5-d09efdf14d0a",
							LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							CurrentChecksumSha256:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
						},
					},
					{OutReq: &filev1.SyncFilesRequest{}},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: "01a2a565-0008-7666-a4f5-d09efdf14d0a", Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
			},
			expectedError: "rpc error: code = InvalidArgument desc = SyncFilesRequest file_uuid is required",
		},
		{
			name: "ControllerError_MidStream",
			h: &handler{
				fileController: &SpyFileController{
					SyncFilesCalls: []SyncFilesCall{
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a565-f95c-7f3b-bc5d-e720ae9f7942"),
								Action: filemodel.SyncActionUpload,
							},
						},
						{OutError: errors.New("connection reset by peer")},
					},
				},
			},
			s: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a565-f95c-7f3b-bc5d-e720ae9f7942",
							LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							CurrentChecksumSha256:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
						},
					},
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a566-6d78-7958-8552-a5009855c96c",
							LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							CurrentChecksumSha256:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
						},
					},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: "01a2a565-f95c-7f3b-bc5d-e720ae9f7942", Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
			},
			expectedError: "cannot sync file: connection reset by peer",
		},
		{
			name: "SendError_MidStream",
			h: &handler{
				fileController: &SpyFileController{
					SyncFilesCalls: []SyncFilesCall{
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a567-14b3-7b85-96a1-74c84e0c036e"),
								Action: filemodel.SyncActionUpload,
							},
						},
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a567-4dcb-77df-bea0-9ca7b7e07246"),
								Action: filemodel.SyncActionConflict,
							},
						},
					},
				},
			},
			s: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a567-14b3-7b85-96a1-74c84e0c036e",
							LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							CurrentChecksumSha256:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
						},
					},
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a567-4dcb-77df-bea0-9ca7b7e07246",
							LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							CurrentChecksumSha256:    "dffd6021bb2bd5b0af676290809ec3a53191dd81c7f70a4b28688a362182986f",
						},
					},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
					{OutError: errors.New("transport is closing")},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: "01a2a567-14b3-7b85-96a1-74c84e0c036e", Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
				{FileUuid: "01a2a567-4dcb-77df-bea0-9ca7b7e07246", Action: filev1.SyncFilesResponse_ACTION_CONFLICT},
			},
			expectedError: "transport is closing",
		},
		{
			name: "Success",
			h: &handler{
				fileController: &SpyFileController{
					SyncFilesCalls: []SyncFilesCall{
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a569-56f1-7400-b39a-420d61775619"),
								Action: filemodel.SyncActionOK,
							},
						},
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a569-5ada-74b8-926d-a33a2f09ddb4"),
								Action: filemodel.SyncActionDelete,
							},
						},
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a569-62aa-7e2d-a428-c6aa13047132"),
								Action: filemodel.SyncActionUpload,
							},
						},
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a569-7634-7031-9f51-f58eb4507452"),
								Action: filemodel.SyncActionDownload,
							},
						},
						{
							OutResp: &filemodel.SyncFilesResponse{
								UUID:   uuid.MustParse("01a2a569-918d-7245-9727-6e121f9314b2"),
								Action: filemodel.SyncActionConflict,
							},
						},
					},
				},
			},
			s: &spySyncFilesStream{
				SpyServerStream: grpctest.SpyServerStream{
					ContextCalls: []grpctest.SpyServerStream_ContextCall{
						{OutContext: ctx},
						{OutContext: ctx},
						{OutContext: ctx},
						{OutContext: ctx},
						{OutContext: ctx},
					},
				},
				RecvCalls: []spySyncFilesRecvCall{
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a569-56f1-7400-b39a-420d61775619",
							LastSyncedChecksumSha256: "2bbd1237ff682ad5196e23b8f525202fa096c608e1e6b438993b9526ddb199ce",
							CurrentChecksumSha256:    "2bbd1237ff682ad5196e23b8f525202fa096c608e1e6b438993b9526ddb199ce",
						},
					},
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a569-5ada-74b8-926d-a33a2f09ddb4",
							LastSyncedChecksumSha256: "a3309d22deeb679530cc045fb31b57dde364df05d41bd2f03927428f3b9fdc44",
							CurrentChecksumSha256:    "a3309d22deeb679530cc045fb31b57dde364df05d41bd2f03927428f3b9fdc44",
						},
					},
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a569-62aa-7e2d-a428-c6aa13047132",
							LastSyncedChecksumSha256: "cc377a973d052c4c6839dd65c784330bd0d943625e8341c757ed67ca59dc91e1",
							CurrentChecksumSha256:    "8172dcbd964efc6eca2ee8febe14cf5f5576b1c6f41bbb9c00b6a376b73ab4c6",
						},
					},
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a569-7634-7031-9f51-f58eb4507452",
							LastSyncedChecksumSha256: "b30e49671b67f0feef7aa83d5610c55b3fc65e2f966e60a9024815b0241572b0",
							CurrentChecksumSha256:    "b30e49671b67f0feef7aa83d5610c55b3fc65e2f966e60a9024815b0241572b0",
						},
					},
					{
						OutReq: &filev1.SyncFilesRequest{
							FileUuid:                 "01a2a569-918d-7245-9727-6e121f9314b2",
							LastSyncedChecksumSha256: "f14bfa67f6b53e9798466dd70392cd4ee77100021c1a3f711c8304728d7d7a91",
							CurrentChecksumSha256:    "b0ab5fdf96a958240c0c139ca1ac2db0a916a43589744f71cf834b2661d2232c",
						},
					},
					{OutError: io.EOF},
				},
				SendCalls: []spySyncFilesSendCall{
					{OutError: nil},
					{OutError: nil},
					{OutError: nil},
					{OutError: nil},
					{OutError: nil},
				},
			},
			expectedResps: []*filev1.SyncFilesResponse{
				{FileUuid: "01a2a569-56f1-7400-b39a-420d61775619", Action: filev1.SyncFilesResponse_ACTION_OK},
				{FileUuid: "01a2a569-5ada-74b8-926d-a33a2f09ddb4", Action: filev1.SyncFilesResponse_ACTION_DELETE},
				{FileUuid: "01a2a569-62aa-7e2d-a428-c6aa13047132", Action: filev1.SyncFilesResponse_ACTION_UPLOAD},
				{FileUuid: "01a2a569-7634-7031-9f51-f58eb4507452", Action: filev1.SyncFilesResponse_ACTION_DOWNLOAD},
				{FileUuid: "01a2a569-918d-7245-9727-6e121f9314b2", Action: filev1.SyncFilesResponse_ACTION_CONFLICT},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.h.SyncFiles(tc.s)

			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}

			var resps []*filev1.SyncFilesResponse
			for _, call := range tc.s.SendCalls {
				resps = append(resps, call.InRes)
			}

			assert.Equal(t, tc.expectedResps, resps)
		})
	}
}

// -------------------------------------------------- Test Doubles --------------------------------------------------

var (
	createdAt = time.Date(2026, time.September, 23, 12, 48, 16, 0, time.UTC)
	updatedAt = time.Date(2026, time.September, 24, 19, 8, 19, 0, time.UTC)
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
	SpyFileController struct {
		GetFileMetadataIndex int
		GetFileMetadataCalls []GetFileMetadataCall

		UploadFileIndex int
		UploadFileCalls []UploadFileCall

		DownloadFileIndex int
		DownloadFileCalls []DownloadFileCall

		SyncFilesIndex int
		SyncFilesCalls []SyncFilesCall
	}

	GetFileMetadataCall struct {
		InCtx    context.Context
		InReq    *filemodel.GetFileMetadataRequest
		OutResp  *filemodel.GetFileMetadataResponse
		OutError error
	}

	UploadFileCall struct {
		InCtx    context.Context
		InReq    iter.Seq2[*filemodel.UploadFileRequest, error]
		OutResp  *filemodel.UploadFileResponse
		OutError error
	}

	DownloadFileCall struct {
		InCtx    context.Context
		InReq    *filemodel.DownloadFileRequest
		OutResps iter.Seq2[*filemodel.DownloadFileResponse, error]
	}

	SyncFilesCall struct {
		InCtx    context.Context
		InReq    *filemodel.SyncFilesRequest
		OutResp  *filemodel.SyncFilesResponse
		OutError error
	}
)

func (s *SpyFileController) GetFileMetadata(ctx context.Context, req *filemodel.GetFileMetadataRequest) (*filemodel.GetFileMetadataResponse, error) {
	if s.GetFileMetadataIndex >= len(s.GetFileMetadataCalls) {
		panic("GetFileMetadata called more times than expected")
	}

	i := s.GetFileMetadataIndex
	s.GetFileMetadataIndex++

	s.GetFileMetadataCalls[i].InCtx = ctx
	s.GetFileMetadataCalls[i].InReq = req

	return s.GetFileMetadataCalls[i].OutResp, s.GetFileMetadataCalls[i].OutError
}

func (s *SpyFileController) UploadFile(ctx context.Context, reqs iter.Seq2[*filemodel.UploadFileRequest, error]) (*filemodel.UploadFileResponse, error) {
	if s.UploadFileIndex >= len(s.UploadFileCalls) {
		panic("UploadFile called more times than expected")
	}

	i := s.UploadFileIndex
	s.UploadFileIndex++

	s.UploadFileCalls[i].InCtx = ctx
	s.UploadFileCalls[i].InReq = reqs

	return s.UploadFileCalls[i].OutResp, s.UploadFileCalls[i].OutError
}

func (s *SpyFileController) DownloadFile(ctx context.Context, req *filemodel.DownloadFileRequest) iter.Seq2[*filemodel.DownloadFileResponse, error] {
	if s.DownloadFileIndex >= len(s.DownloadFileCalls) {
		panic("DownloadFile called more times than expected")
	}

	i := s.DownloadFileIndex
	s.DownloadFileIndex++

	s.DownloadFileCalls[i].InCtx = ctx
	s.DownloadFileCalls[i].InReq = req

	return s.DownloadFileCalls[i].OutResps
}

func (s *SpyFileController) SyncFiles(ctx context.Context, req *filemodel.SyncFilesRequest) (*filemodel.SyncFilesResponse, error) {
	if s.SyncFilesIndex >= len(s.SyncFilesCalls) {
		panic("SyncFiles called more times than expected")
	}

	i := s.SyncFilesIndex
	s.SyncFilesIndex++

	s.SyncFilesCalls[i].InCtx = ctx
	s.SyncFilesCalls[i].InReq = req

	return s.SyncFilesCalls[i].OutResp, s.SyncFilesCalls[i].OutError
}
