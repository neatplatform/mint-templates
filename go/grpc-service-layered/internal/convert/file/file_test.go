package file

import (
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"

	"google.golang.org/protobuf/types/known/timestamppb"

	filev1 "grpc-service-layered/gen/file/v1"
	filemodel "grpc-service-layered/internal/model/file"
)

func TestFileMetadataModelToProto(t *testing.T) {
	createdAt := time.Date(2026, time.September, 7, 10, 27, 6, 0, time.UTC)
	updatedAt := time.Date(2026, time.September, 8, 19, 8, 19, 0, time.UTC)

	tests := []struct {
		name           string
		m              *filemodel.FileMetadata
		expectedError  string
		expectedResult *filev1.FileMetadata
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "FileMetadata cannot be nil",
		},
		{
			name: "NilUUID",
			m: &filemodel.FileMetadata{
				UUID: uuid.Nil(),
			},
			expectedError: "FileMetadata UUID is required",
		},
		{
			name: "EmptyName",
			m: &filemodel.FileMetadata{
				UUID: uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Name: "",
			},
			expectedError: "FileMetadata Name is required",
		},
		{
			name: "EmptyContentType",
			m: &filemodel.FileMetadata{
				UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Name:        "test.txt",
				ContentType: "",
			},
			expectedError: "FileMetadata ContentType is required",
		},
		{
			name: "ZeroSize",
			m: &filemodel.FileMetadata{
				UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Name:        "test.txt",
				ContentType: "text/plain",
				Size:        0,
			},
			expectedError: "FileMetadata Size must be greater than zero",
		},
		{
			name: "NegativeSize",
			m: &filemodel.FileMetadata{
				UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Name:        "test.txt",
				ContentType: "text/plain",
				Size:        -1,
			},
			expectedError: "FileMetadata Size must be greater than zero",
		},
		{
			name: "EmptyChecksum",
			m: &filemodel.FileMetadata{
				UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Name:        "test.txt",
				ContentType: "text/plain",
				Size:        1024,
				Checksum:    "",
			},
			expectedError: "FileMetadata Checksum is required",
		},
		{
			name: "ZeroCreatedAt",
			m: &filemodel.FileMetadata{
				UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Name:        "test.txt",
				ContentType: "text/plain",
				Size:        1024,
				Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CreatedAt:   time.Time{},
			},
			expectedError: "FileMetadata CreatedAt is required",
		},
		{
			name: "ZeroUpdatedAt",
			m: &filemodel.FileMetadata{
				UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Name:        "test.txt",
				ContentType: "text/plain",
				Size:        1024,
				Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CreatedAt:   createdAt,
				UpdatedAt:   time.Time{},
			},
			expectedError: "FileMetadata UpdatedAt is required",
		},
		{
			name: "OK",
			m: &filemodel.FileMetadata{
				UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Name:        "test.txt",
				ContentType: "text/plain",
				Size:        1024,
				Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CreatedAt:   createdAt,
				UpdatedAt:   updatedAt,
			},
			expectedResult: &filev1.FileMetadata{
				Uuid:           "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				Name:           "test.txt",
				ContentType:    "text/plain",
				SizeBytes:      1024,
				ChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CreatedAt:      timestamppb.New(createdAt),
				UpdatedAt:      timestamppb.New(updatedAt),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := FileMetadataModelToProto(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestFileChunkProtoToModel(t *testing.T) {
	tests := []struct {
		name           string
		m              *filev1.FileChunk
		expectedError  string
		expectedResult *filemodel.FileChunk
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "FileChunk cannot be nil",
		},
		{
			name: "EmptyData",
			m: &filev1.FileChunk{
				Data: nil,
			},
			expectedError: "FileChunk data cannot be empty",
		},
		{
			name: "NegativeOffset",
			m: &filev1.FileChunk{
				Data:   []byte("Hello, World!"),
				Offset: -1,
			},
			expectedError: "FileChunk offset must be non-negative",
		},
		{
			name: "OK",
			m: &filev1.FileChunk{
				Data:   []byte("Hello, World!"),
				Offset: 2048,
			},
			expectedResult: &filemodel.FileChunk{
				Data:   []byte("Hello, World!"),
				Offset: 2048,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := FileChunkProtoToModel(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestFileChunkModelToProto(t *testing.T) {
	tests := []struct {
		name           string
		m              *filemodel.FileChunk
		expectedError  string
		expectedResult *filev1.FileChunk
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "FileChunk cannot be nil",
		},
		{
			name: "EmptyData",
			m: &filemodel.FileChunk{
				Data: nil,
			},
			expectedError: "FileChunk data cannot be empty",
		},
		{
			name: "NegativeOffset",
			m: &filemodel.FileChunk{
				Data:   []byte("Hello, World!"),
				Offset: -1,
			},
			expectedError: "FileChunk offset must be non-negative",
		},
		{
			name: "OK",
			m: &filemodel.FileChunk{
				Data:   []byte("Hello, World!"),
				Offset: 2048,
			},
			expectedResult: &filev1.FileChunk{
				Data:   []byte("Hello, World!"),
				Offset: 2048,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := FileChunkModelToProto(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestGetFileMetadataRequestProtoToModel(t *testing.T) {
	tests := []struct {
		name           string
		m              *filev1.GetFileMetadataRequest
		expectedError  string
		expectedResult *filemodel.GetFileMetadataRequest
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "GetFileMetadataRequest cannot be nil",
		},
		{
			name: "EmptyFileUUID",
			m: &filev1.GetFileMetadataRequest{
				FileUuid: "",
			},
			expectedError: "GetFileMetadataRequest file_uuid is required",
		},
		{
			name: "InvalidFileUUID",
			m: &filev1.GetFileMetadataRequest{
				FileUuid: "not-a-uuid",
			},
			expectedError: "GetFileMetadataRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "OK",
			m: &filev1.GetFileMetadataRequest{
				FileUuid: "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
			},
			expectedResult: &filemodel.GetFileMetadataRequest{
				UUID: uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := GetFileMetadataRequestProtoToModel(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestGetFileMetadataResponseModelToProto(t *testing.T) {
	createdAt := time.Date(2026, time.September, 7, 10, 27, 6, 0, time.UTC)
	updatedAt := time.Date(2026, time.September, 8, 19, 8, 19, 0, time.UTC)

	tests := []struct {
		name           string
		m              *filemodel.GetFileMetadataResponse
		expectedError  string
		expectedResult *filev1.GetFileMetadataResponse
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "GetFileMetadataResponse cannot be nil",
		},
		{
			name: "InvalidMetadata",
			m: &filemodel.GetFileMetadataResponse{
				Metadata: filemodel.FileMetadata{},
			},
			expectedError: "FileMetadata UUID is required",
		},
		{
			name: "OK",
			m: &filemodel.GetFileMetadataResponse{
				Metadata: filemodel.FileMetadata{
					UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
					Name:        "test.txt",
					ContentType: "text/plain",
					Size:        1024,
					Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:   createdAt,
					UpdatedAt:   updatedAt,
				},
			},
			expectedResult: &filev1.GetFileMetadataResponse{
				Metadata: &filev1.FileMetadata{
					Uuid:           "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
					Name:           "test.txt",
					ContentType:    "text/plain",
					SizeBytes:      1024,
					ChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:      timestamppb.New(createdAt),
					UpdatedAt:      timestamppb.New(updatedAt),
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := GetFileMetadataResponseModelToProto(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestUploadFileRequestProtoToModel(t *testing.T) {
	tests := []struct {
		name           string
		m              *filev1.UploadFileRequest
		expectedError  string
		expectedResult *filemodel.UploadFileRequest
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "UploadFileRequest cannot be nil",
		},
		{
			name: "InvalidMetadata",
			m: &filev1.UploadFileRequest{
				Data: &filev1.UploadFileRequest_Metadata{
					Metadata: &filev1.UploadFileMetadata{},
				},
			},
			expectedError: "UploadFileMetadata name is required",
		},
		{
			name: "MetadataOK",
			m: &filev1.UploadFileRequest{
				Data: &filev1.UploadFileRequest_Metadata{
					Metadata: &filev1.UploadFileMetadata{
						Name:        "test.txt",
						ContentType: "text/plain",
						SizeBytes:   1024,
					},
				},
			},
			expectedResult: &filemodel.UploadFileRequest{
				Metadata: &filemodel.UploadFileMetadata{
					Name:        "test.txt",
					ContentType: "text/plain",
					Size:        1024,
				},
			},
		},
		{
			name: "InvalidChunk",
			m: &filev1.UploadFileRequest{
				Data: &filev1.UploadFileRequest_Chunk{
					Chunk: &filev1.FileChunk{},
				},
			},
			expectedError: "FileChunk data cannot be empty",
		},
		{
			name: "ChunkOK",
			m: &filev1.UploadFileRequest{
				Data: &filev1.UploadFileRequest_Chunk{
					Chunk: &filev1.FileChunk{
						Data:   []byte("Hello, World!"),
						Offset: 2048,
					},
				},
			},
			expectedResult: &filemodel.UploadFileRequest{
				Chunk: &filemodel.FileChunk{
					Data:   []byte("Hello, World!"),
					Offset: 2048,
				},
			},
		},
		{
			name:          "NeitherSet",
			m:             &filev1.UploadFileRequest{},
			expectedError: "UploadFileRequest must have either metadata or chunk set",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := UploadFileRequestProtoToModel(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestUploadFileMetadataProtoToModel(t *testing.T) {
	tests := []struct {
		name           string
		m              *filev1.UploadFileMetadata
		expectedError  string
		expectedResult *filemodel.UploadFileMetadata
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "UploadFileMetadata cannot be nil",
		},
		{
			name: "EmptyName",
			m: &filev1.UploadFileMetadata{
				Name: "",
			},
			expectedError: "UploadFileMetadata name is required",
		},
		{
			name: "EmptyContentType",
			m: &filev1.UploadFileMetadata{
				Name:        "test.txt",
				ContentType: "",
			},
			expectedError: "UploadFileMetadata content_type is required",
		},
		{
			name: "ZeroSize",
			m: &filev1.UploadFileMetadata{
				Name:        "test.txt",
				ContentType: "text/plain",
				SizeBytes:   0,
			},
			expectedError: "UploadFileMetadata size_bytes must be greater than zero",
		},
		{
			name: "NegativeSize",
			m: &filev1.UploadFileMetadata{
				Name:        "test.txt",
				ContentType: "text/plain",
				SizeBytes:   -1,
			},
			expectedError: "UploadFileMetadata size_bytes must be greater than zero",
		},
		{
			name: "OK_NewFile",
			m: &filev1.UploadFileMetadata{
				Name:        "test.txt",
				ContentType: "text/plain",
				SizeBytes:   1024,
			},
			expectedResult: &filemodel.UploadFileMetadata{
				Name:        "test.txt",
				ContentType: "text/plain",
				Size:        1024,
			},
		},
		{
			name: "ChecksumWithoutUUID",
			m: &filev1.UploadFileMetadata{
				Name:                     "test.txt",
				ContentType:              "text/plain",
				SizeBytes:                1024,
				FileUuid:                 "",
				LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			},
			expectedError: "UploadFileMetadata last_synced_checksum_sha256 requires file_uuid",
		},
		{
			name: "InvalidUUID",
			m: &filev1.UploadFileMetadata{
				Name:                     "test.txt",
				ContentType:              "text/plain",
				SizeBytes:                1024,
				FileUuid:                 "invalid-uuid",
				LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			},
			expectedError: "UploadFileMetadata file_uuid is invalid: invalid uuid",
		},
		{
			name: "NilUUID",
			m: &filev1.UploadFileMetadata{
				Name:                     "test.txt",
				ContentType:              "text/plain",
				SizeBytes:                1024,
				FileUuid:                 "00000000-0000-0000-0000-000000000000",
				LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			},
			expectedError: "UploadFileMetadata file_uuid cannot be the nil UUID",
		},
		{
			name: "UUIDWithoutChecksum",
			m: &filev1.UploadFileMetadata{
				Name:                     "test.txt",
				ContentType:              "text/plain",
				SizeBytes:                1024,
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "",
			},
			expectedError: "UploadFileMetadata last_synced_checksum_sha256 is required with file_uuid",
		},
		{
			name: "InvalidChecksum",
			m: &filev1.UploadFileMetadata{
				Name:                     "test.txt",
				ContentType:              "text/plain",
				SizeBytes:                1024,
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "abc123",
			},
			expectedError: "UploadFileMetadata last_synced_checksum_sha256 is invalid: must be a hex-encoded SHA-256 checksum",
		},
		{
			name: "OK_ExistingFile",
			m: &filev1.UploadFileMetadata{
				Name:                     "test.txt",
				ContentType:              "text/plain",
				SizeBytes:                1024,
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			},
			expectedResult: &filemodel.UploadFileMetadata{
				Name:               "test.txt",
				ContentType:        "text/plain",
				Size:               1024,
				UUID:               uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				LastSyncedChecksum: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			},
		},
		{
			name: "OK_UppercaseChecksum",
			m: &filev1.UploadFileMetadata{
				Name:                     "test.txt",
				ContentType:              "text/plain",
				SizeBytes:                1024,
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "E3B0C44298FC1C149AFBF4C8996FB92427AE41E4649B934CA495991B7852B855",
			},
			expectedResult: &filemodel.UploadFileMetadata{
				Name:               "test.txt",
				ContentType:        "text/plain",
				Size:               1024,
				UUID:               uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				LastSyncedChecksum: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := UploadFileMetadataProtoToModel(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestUploadFileResponseModelToProto(t *testing.T) {
	createdAt := time.Date(2026, time.September, 7, 10, 27, 6, 0, time.UTC)
	updatedAt := time.Date(2026, time.September, 8, 19, 8, 19, 0, time.UTC)

	tests := []struct {
		name           string
		m              *filemodel.UploadFileResponse
		expectedError  string
		expectedResult *filev1.UploadFileResponse
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "UploadFileResponse cannot be nil",
		},
		{
			name: "InvalidMetadata",
			m: &filemodel.UploadFileResponse{
				Metadata: filemodel.FileMetadata{},
			},
			expectedError: "FileMetadata UUID is required",
		},
		{
			name: "OK",
			m: &filemodel.UploadFileResponse{
				Metadata: filemodel.FileMetadata{
					UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
					Name:        "test.txt",
					ContentType: "text/plain",
					Size:        1024,
					Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:   createdAt,
					UpdatedAt:   updatedAt,
				},
			},
			expectedResult: &filev1.UploadFileResponse{
				Metadata: &filev1.FileMetadata{
					Uuid:           "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
					Name:           "test.txt",
					ContentType:    "text/plain",
					SizeBytes:      1024,
					ChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:      timestamppb.New(createdAt),
					UpdatedAt:      timestamppb.New(updatedAt),
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := UploadFileResponseModelToProto(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestDownloadFileRequestProtoToModel(t *testing.T) {
	tests := []struct {
		name           string
		m              *filev1.DownloadFileRequest
		expectedError  string
		expectedResult *filemodel.DownloadFileRequest
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "DownloadFileRequest cannot be nil",
		},
		{
			name: "EmptyFileUUID",
			m: &filev1.DownloadFileRequest{
				FileUuid: "",
			},
			expectedError: "DownloadFileRequest file_uuid is required",
		},
		{
			name: "InvalidFileUUID",
			m: &filev1.DownloadFileRequest{
				FileUuid: "not-a-uuid",
			},
			expectedError: "DownloadFileRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "OK",
			m: &filev1.DownloadFileRequest{
				FileUuid: "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
			},
			expectedResult: &filemodel.DownloadFileRequest{
				UUID: uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := DownloadFileRequestProtoToModel(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestDownloadFileResponseModelToProto(t *testing.T) {
	createdAt := time.Date(2026, time.September, 7, 10, 27, 6, 0, time.UTC)
	updatedAt := time.Date(2026, time.September, 8, 19, 8, 19, 0, time.UTC)

	tests := []struct {
		name           string
		m              *filemodel.DownloadFileResponse
		expectedError  string
		expectedResult *filev1.DownloadFileResponse
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "DownloadFileResponse cannot be nil",
		},
		{
			name: "InvalidMetadata",
			m: &filemodel.DownloadFileResponse{
				Metadata: &filemodel.FileMetadata{},
			},
			expectedError: "FileMetadata UUID is required",
		},
		{
			name: "MetadataOK",
			m: &filemodel.DownloadFileResponse{
				Metadata: &filemodel.FileMetadata{
					UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
					Name:        "test.txt",
					ContentType: "text/plain",
					Size:        1024,
					Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:   createdAt,
					UpdatedAt:   updatedAt,
				},
			},
			expectedResult: &filev1.DownloadFileResponse{
				Data: &filev1.DownloadFileResponse_Metadata{
					Metadata: &filev1.FileMetadata{
						Uuid:           "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
						Name:           "test.txt",
						ContentType:    "text/plain",
						SizeBytes:      1024,
						ChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
						CreatedAt:      timestamppb.New(createdAt),
						UpdatedAt:      timestamppb.New(updatedAt),
					},
				},
			},
		},
		{
			name: "InvalidChunk",
			m: &filemodel.DownloadFileResponse{
				Chunk: &filemodel.FileChunk{},
			},
			expectedError: "FileChunk data cannot be empty",
		},
		{
			name: "ChunkOK",
			m: &filemodel.DownloadFileResponse{
				Chunk: &filemodel.FileChunk{
					Data:   []byte("Hello, World!"),
					Offset: 2048,
				},
			},
			expectedResult: &filev1.DownloadFileResponse{
				Data: &filev1.DownloadFileResponse_Chunk{
					Chunk: &filev1.FileChunk{
						Data:   []byte("Hello, World!"),
						Offset: 2048,
					},
				},
			},
		},
		{
			name:          "NeitherSet",
			m:             &filemodel.DownloadFileResponse{},
			expectedError: "DownloadFileResponse must have either metadata or chunk set",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := DownloadFileResponseModelToProto(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestSyncFilesRequestProtoToModel(t *testing.T) {
	tests := []struct {
		name           string
		m              *filev1.SyncFilesRequest
		expectedError  string
		expectedResult *filemodel.SyncFilesRequest
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "SyncFilesRequest cannot be nil",
		},
		{
			name: "EmptyFileUUID",
			m: &filev1.SyncFilesRequest{
				FileUuid: "",
			},
			expectedError: "SyncFilesRequest file_uuid is required",
		},
		{
			name: "InvalidFileUUID",
			m: &filev1.SyncFilesRequest{
				FileUuid: "not-a-uuid",
			},
			expectedError: "SyncFilesRequest file_uuid is invalid: invalid uuid",
		},
		{
			name: "EmptyLastSyncedChecksum",
			m: &filev1.SyncFilesRequest{
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "",
			},
			expectedError: "SyncFilesRequest last_synced_checksum_sha256 is required",
		},
		{
			name: "EmptyCurrentChecksum",
			m: &filev1.SyncFilesRequest{
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CurrentChecksumSha256:    "",
			},
			expectedError: "SyncFilesRequest current_checksum_sha256 is required",
		},
		{
			name: "InvalidLastSyncedChecksum",
			m: &filev1.SyncFilesRequest{
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
				CurrentChecksumSha256:    "a28b2c91a9ffbc96aebbf06d5ff3f022a2f6524fac4bffa46e2d3b4dd7e9b153",
			},
			expectedError: "SyncFilesRequest last_synced_checksum_sha256 is invalid: must be a hex-encoded SHA-256 checksum",
		},
		{
			name: "InvalidCurrentChecksum",
			m: &filev1.SyncFilesRequest{
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CurrentChecksumSha256:    "a28b2c91a9ffbc96aebbf06d5ff3f022a2f6524f",
			},
			expectedError: "SyncFilesRequest current_checksum_sha256 is invalid: must be a hex-encoded SHA-256 checksum",
		},
		{
			name: "OK",
			m: &filev1.SyncFilesRequest{
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CurrentChecksumSha256:    "a28b2c91a9ffbc96aebbf06d5ff3f022a2f6524fac4bffa46e2d3b4dd7e9b153",
			},
			expectedResult: &filemodel.SyncFilesRequest{
				UUID:               uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				LastSyncedChecksum: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CurrentChecksum:    "a28b2c91a9ffbc96aebbf06d5ff3f022a2f6524fac4bffa46e2d3b4dd7e9b153",
			},
		},
		{
			name: "OK_UppercaseChecksums",
			m: &filev1.SyncFilesRequest{
				FileUuid:                 "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				LastSyncedChecksumSha256: "E3B0C44298FC1C149AFBF4C8996FB92427AE41E4649B934CA495991B7852B855",
				CurrentChecksumSha256:    "A28B2C91A9FFBC96AEBBF06D5FF3F022A2F6524FAC4BFFA46E2D3B4DD7E9B153",
			},
			expectedResult: &filemodel.SyncFilesRequest{
				UUID:               uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				LastSyncedChecksum: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CurrentChecksum:    "a28b2c91a9ffbc96aebbf06d5ff3f022a2f6524fac4bffa46e2d3b4dd7e9b153",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := SyncFilesRequestProtoToModel(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestSyncFilesResponseModelToProto(t *testing.T) {
	tests := []struct {
		name           string
		m              *filemodel.SyncFilesResponse
		expectedError  string
		expectedResult *filev1.SyncFilesResponse
	}{
		{
			name:          "NilModel",
			m:             nil,
			expectedError: "SyncFilesResponse cannot be nil",
		},
		{
			name: "NilUUID",
			m: &filemodel.SyncFilesResponse{
				UUID: uuid.Nil(),
			},
			expectedError: "SyncFilesResponse UUID is required",
		},
		{
			name: "OK",
			m: &filemodel.SyncFilesResponse{
				UUID:   uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Action: filemodel.SyncActionUpload,
			},
			expectedResult: &filev1.SyncFilesResponse{
				FileUuid: "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				Action:   filev1.SyncFilesResponse_ACTION_UPLOAD,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := SyncFilesResponseModelToProto(tc.m)

			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			} else {
				assert.Nil(t, result)
				assert.EqualError(t, err, tc.expectedError)
			}
		})
	}
}

func TestSyncActionModelToProto(t *testing.T) {
	tests := []struct {
		name           string
		m              filemodel.SyncAction
		expectedResult filev1.SyncFilesResponse_Action
	}{
		{
			name:           "Unspecified",
			m:              filemodel.SyncActionUnspecified,
			expectedResult: filev1.SyncFilesResponse_ACTION_UNSPECIFIED,
		},
		{
			name:           "OK",
			m:              filemodel.SyncActionOK,
			expectedResult: filev1.SyncFilesResponse_ACTION_OK,
		},
		{
			name:           "Delete",
			m:              filemodel.SyncActionDelete,
			expectedResult: filev1.SyncFilesResponse_ACTION_DELETE,
		},
		{
			name:           "Upload",
			m:              filemodel.SyncActionUpload,
			expectedResult: filev1.SyncFilesResponse_ACTION_UPLOAD,
		},
		{
			name:           "Download",
			m:              filemodel.SyncActionDownload,
			expectedResult: filev1.SyncFilesResponse_ACTION_DOWNLOAD,
		},
		{
			name:           "Conflict",
			m:              filemodel.SyncActionConflict,
			expectedResult: filev1.SyncFilesResponse_ACTION_CONFLICT,
		},
		{
			name:           "Unknown",
			m:              filemodel.SyncAction(99),
			expectedResult: filev1.SyncFilesResponse_ACTION_UNSPECIFIED,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := SyncActionModelToProto(tc.m)
			assert.Equal(t, tc.expectedResult, result)
		})
	}
}
