package file

import (
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
)

func TestFileMetadata(t *testing.T) {
	tests := []struct {
		name           string
		m              *FileMetadata
		expectedString string
	}{
		{
			name: "OK",
			m: &FileMetadata{
				UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Name:        "test.txt",
				ContentType: "text/plain",
				Size:        1024,
				Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CreatedAt:   time.Date(2026, time.September, 7, 10, 27, 6, 0, time.UTC),
				UpdatedAt:   time.Date(2026, time.September, 8, 19, 8, 19, 0, time.UTC),
			},
			expectedString: "FileMetadata{uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8, name=test.txt, contentType=text/plain, size=1024, checksum=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855, createdAt=2026-09-07T10:27:06Z, updatedAt=2026-09-08T19:08:19Z}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestFileChunk(t *testing.T) {
	tests := []struct {
		name           string
		m              *FileChunk
		expectedString string
	}{
		{
			name: "OK",
			m: &FileChunk{
				Data:   []byte("Hello, World!"),
				Offset: 2048,
			},
			expectedString: "FileChunk{offset=2048, size=13}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestGetFileMetadataRequest(t *testing.T) {
	tests := []struct {
		name           string
		m              *GetFileMetadataRequest
		expectedString string
	}{
		{
			name: "OK",
			m: &GetFileMetadataRequest{
				UUID: uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
			},
			expectedString: "GetFileMetadataRequest{uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestGetFileMetadataResponse(t *testing.T) {
	tests := []struct {
		name           string
		m              *GetFileMetadataResponse
		expectedString string
	}{
		{
			name: "OK",
			m: &GetFileMetadataResponse{
				Metadata: FileMetadata{
					UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
					Name:        "test.txt",
					ContentType: "text/plain",
					Size:        1024,
					Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:   time.Date(2026, time.September, 7, 10, 27, 6, 0, time.UTC),
					UpdatedAt:   time.Date(2026, time.September, 8, 19, 8, 19, 0, time.UTC),
				},
			},
			expectedString: "GetFileMetadataResponse{metadata=FileMetadata{uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8, name=test.txt, contentType=text/plain, size=1024, checksum=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855, createdAt=2026-09-07T10:27:06Z, updatedAt=2026-09-08T19:08:19Z}}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestUploadFileRequest(t *testing.T) {
	tests := []struct {
		name           string
		m              *UploadFileRequest
		expectedString string
	}{
		{
			name:           "Empty",
			m:              &UploadFileRequest{},
			expectedString: "UploadFileRequest{}",
		},
		{
			name: "Metadata",
			m: &UploadFileRequest{
				Metadata: &UploadFileMetadata{
					Name:        "test.txt",
					ContentType: "text/plain",
					Size:        1024,
				},
			},
			expectedString: "UploadFileRequest{metadata=UploadFileMetadata{name=test.txt, contentType=text/plain, size=1024, uuid=00000000-0000-0000-0000-000000000000, lastSyncedChecksum=}}",
		},
		{
			name: "Chunk",
			m: &UploadFileRequest{
				Chunk: &FileChunk{
					Data:   []byte("hello world"),
					Offset: 2048,
				},
			},
			expectedString: "UploadFileRequest{chunk=FileChunk{offset=2048, size=11}}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestUploadFileMetadata(t *testing.T) {
	tests := []struct {
		name           string
		m              *UploadFileMetadata
		expectedString string
	}{
		{
			name: "NewFile",
			m: &UploadFileMetadata{
				Name:        "test.txt",
				ContentType: "text/plain",
				Size:        1024,
			},
			expectedString: "UploadFileMetadata{name=test.txt, contentType=text/plain, size=1024, uuid=00000000-0000-0000-0000-000000000000, lastSyncedChecksum=}",
		},
		{
			name: "ExistingFile",
			m: &UploadFileMetadata{
				Name:               "test.txt",
				ContentType:        "text/plain",
				Size:               1024,
				UUID:               uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				LastSyncedChecksum: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			},
			expectedString: "UploadFileMetadata{name=test.txt, contentType=text/plain, size=1024, uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8, lastSyncedChecksum=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestUploadFileResponse(t *testing.T) {
	tests := []struct {
		name           string
		m              *UploadFileResponse
		expectedString string
	}{
		{
			name: "OK",
			m: &UploadFileResponse{
				Metadata: FileMetadata{
					UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
					Name:        "test.txt",
					ContentType: "text/plain",
					Size:        1024,
					Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:   time.Date(2026, time.September, 7, 10, 27, 6, 0, time.UTC),
					UpdatedAt:   time.Date(2026, time.September, 8, 19, 8, 19, 0, time.UTC),
				},
			},
			expectedString: "UploadFileResponse{metadata=FileMetadata{uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8, name=test.txt, contentType=text/plain, size=1024, checksum=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855, createdAt=2026-09-07T10:27:06Z, updatedAt=2026-09-08T19:08:19Z}}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestDownloadFileRequest(t *testing.T) {
	tests := []struct {
		name           string
		m              *DownloadFileRequest
		expectedString string
	}{
		{
			name: "OK",
			m: &DownloadFileRequest{
				UUID: uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
			},
			expectedString: "DownloadFileRequest{uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestDownloadFileResponse(t *testing.T) {
	tests := []struct {
		name           string
		m              *DownloadFileResponse
		expectedString string
	}{
		{
			name:           "Empty",
			m:              &DownloadFileResponse{},
			expectedString: "DownloadFileResponse{}",
		},
		{
			name: "Metadata",
			m: &DownloadFileResponse{
				Metadata: &FileMetadata{
					UUID:        uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
					Name:        "test.txt",
					ContentType: "text/plain",
					Size:        1024,
					Checksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					CreatedAt:   time.Date(2026, time.September, 7, 10, 27, 6, 0, time.UTC),
					UpdatedAt:   time.Date(2026, time.September, 8, 19, 8, 19, 0, time.UTC),
				},
			},
			expectedString: "DownloadFileResponse{metadata=FileMetadata{uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8, name=test.txt, contentType=text/plain, size=1024, checksum=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855, createdAt=2026-09-07T10:27:06Z, updatedAt=2026-09-08T19:08:19Z}}",
		},
		{
			name: "Chunk",
			m: &DownloadFileResponse{
				Chunk: &FileChunk{
					Data:   []byte("hello world"),
					Offset: 2048,
				},
			},
			expectedString: "DownloadFileResponse{chunk=FileChunk{offset=2048, size=11}}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestSyncFilesRequest(t *testing.T) {
	tests := []struct {
		name           string
		m              *SyncFilesRequest
		expectedString string
	}{
		{
			name: "OK",
			m: &SyncFilesRequest{
				UUID:               uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				LastSyncedChecksum: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CurrentChecksum:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			},
			expectedString: "SyncFilesRequest{uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8, lastSyncedChecksum=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855, currentChecksum=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855}",
		},
		{
			name: "Modified",
			m: &SyncFilesRequest{
				UUID:               uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				LastSyncedChecksum: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				CurrentChecksum:    "a28b2c91a9ffbc96aebbf06d5ff3f022a2f6524fac4bffa46e2d3b4dd7e9b153",
			},
			expectedString: "SyncFilesRequest{uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8, lastSyncedChecksum=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855, currentChecksum=a28b2c91a9ffbc96aebbf06d5ff3f022a2f6524fac4bffa46e2d3b4dd7e9b153}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestSyncFilesResponse(t *testing.T) {
	tests := []struct {
		name           string
		m              *SyncFilesResponse
		expectedString string
	}{
		{
			name: "OK",
			m: &SyncFilesResponse{
				UUID:   uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8"),
				Action: SyncActionUpload,
			},
			expectedString: "SyncFilesResponse{uuid=6ba7b810-9dad-11d1-80b4-00c04fd430c8, action=Upload}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}

func TestSyncAction(t *testing.T) {
	tests := []struct {
		name           string
		m              SyncAction
		expectedString string
	}{
		{
			name:           "Unspecified",
			m:              SyncActionUnspecified,
			expectedString: "Unspecified",
		},
		{
			name:           "OK",
			m:              SyncActionOK,
			expectedString: "OK",
		},
		{
			name:           "Delete",
			m:              SyncActionDelete,
			expectedString: "Delete",
		},
		{
			name:           "Upload",
			m:              SyncActionUpload,
			expectedString: "Upload",
		},
		{
			name:           "Download",
			m:              SyncActionDownload,
			expectedString: "Download",
		},
		{
			name:           "Conflict",
			m:              SyncActionConflict,
			expectedString: "Conflict",
		},
		{
			name:           "Unknown",
			m:              SyncAction(99),
			expectedString: "Unspecified",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedString, tc.m.String())
		})
	}
}
