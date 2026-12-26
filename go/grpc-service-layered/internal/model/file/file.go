// package file contains the domain-specific models in layered architecture.
package file

import (
	"fmt"
	"time"
	"uuid"
)

// FileMetadata is the canonical representation of a file resource.
type FileMetadata struct {
	UUID        uuid.UUID // Unique, server-assigned identifier of the file.
	Name        string    // Original file name, including extension.
	ContentType string    // IANA media type of the file's content.
	Size        int64     // Size of the file's content in bytes.
	Checksum    string    // Lowercase hex-encoded SHA-256 checksum of the file's content.
	CreatedAt   time.Time // Time the file was first uploaded.
	UpdatedAt   time.Time // Time the file's content was last modified.
}

// String implements the fmt.Stringer interface.
func (m *FileMetadata) String() string {
	return fmt.Sprintf("FileMetadata{uuid=%s, name=%s, contentType=%s, size=%d, checksum=%s, createdAt=%s, updatedAt=%s}",
		m.UUID,
		m.Name,
		m.ContentType,
		m.Size,
		m.Checksum,
		m.CreatedAt.Format(time.RFC3339),
		m.UpdatedAt.Format(time.RFC3339),
	)
}

// FileChunk is a contiguous piece of a file's content.
type FileChunk struct {
	Data   []byte // The chunk's content.
	Offset int64  // The byte offset of this chunk within the file.
}

// String implements the fmt.Stringer interface.
func (m *FileChunk) String() string {
	return fmt.Sprintf("FileChunk{offset=%d, size=%d}",
		m.Offset,
		len(m.Data),
	)
}

// GetFileMetadataRequest identifies the file to look up.
type GetFileMetadataRequest struct {
	UUID uuid.UUID
}

// String implements the fmt.Stringer interface.
func (m *GetFileMetadataRequest) String() string {
	return fmt.Sprintf("GetFileMetadataRequest{uuid=%s}",
		m.UUID,
	)
}

// GetFileMetadataResponse carries the requested file's metadata.
type GetFileMetadataResponse struct {
	Metadata FileMetadata
}

// String implements the fmt.Stringer interface.
func (m *GetFileMetadataResponse) String() string {
	return fmt.Sprintf("GetFileMetadataResponse{metadata=%s}",
		&m.Metadata,
	)
}

// UploadFileRequest carries either the metadata for a file or a piece of its content.
// Exactly one of Metadata or Chunk is set.
type UploadFileRequest struct {
	Metadata *UploadFileMetadata
	Chunk    *FileChunk
}

// String implements the fmt.Stringer interface.
func (m *UploadFileRequest) String() string {
	switch {
	case m.Metadata != nil:
		return fmt.Sprintf("UploadFileRequest{metadata=%s}", m.Metadata)
	case m.Chunk != nil:
		return fmt.Sprintf("UploadFileRequest{chunk=%s}", m.Chunk)
	default:
		return "UploadFileRequest{}"
	}
}

// UploadFileMetadata carries the client-supplied attributes needed to create or replace a file.
type UploadFileMetadata struct {
	Name               string    // The file name, including extension.
	ContentType        string    // IANA media type of the file's content.
	Size               int64     // The expected size of the file's content in bytes.
	UUID               uuid.UUID // UUID of the existing file to replace. Nil to create a new file.
	LastSyncedChecksum string    // Last checksum synced with the server. Empty if creating a new file.
}

// String implements the fmt.Stringer interface.
func (m *UploadFileMetadata) String() string {
	return fmt.Sprintf("UploadFileMetadata{name=%s, contentType=%s, size=%d, uuid=%s, lastSyncedChecksum=%s}",
		m.Name,
		m.ContentType,
		m.Size,
		m.UUID,
		m.LastSyncedChecksum,
	)
}

// UploadFileResponse describes the file as stored by the server once an upload completes.
type UploadFileResponse struct {
	Metadata FileMetadata
}

// String implements the fmt.Stringer interface.
func (m *UploadFileResponse) String() string {
	return fmt.Sprintf("UploadFileResponse{metadata=%s}",
		&m.Metadata,
	)
}

// DownloadFileRequest identifies the file to download.
type DownloadFileRequest struct {
	UUID uuid.UUID
}

// String implements the fmt.Stringer interface.
func (m *DownloadFileRequest) String() string {
	return fmt.Sprintf("DownloadFileRequest{uuid=%s}",
		m.UUID,
	)
}

// DownloadFileResponse carries either the metadata for a file or a piece of its content.
// Exactly one of Metadata or Chunk is set.
type DownloadFileResponse struct {
	Metadata *FileMetadata
	Chunk    *FileChunk
}

// String implements the fmt.Stringer interface.
func (m *DownloadFileResponse) String() string {
	switch {
	case m.Metadata != nil:
		return fmt.Sprintf("DownloadFileResponse{metadata=%s}", m.Metadata)
	case m.Chunk != nil:
		return fmt.Sprintf("DownloadFileResponse{chunk=%s}", m.Chunk)
	default:
		return "DownloadFileResponse{}"
	}
}

// SyncFilesRequest reports the state of one file as currently held by the client.
type SyncFilesRequest struct {
	UUID               uuid.UUID // UUID of the file.
	LastSyncedChecksum string    // Last checksum synced with the server.
	CurrentChecksum    string    // Checksum of the client's current local copy.
}

// String implements the fmt.Stringer interface.
func (m *SyncFilesRequest) String() string {
	return fmt.Sprintf("SyncFilesRequest{uuid=%s, lastSyncedChecksum=%s, currentChecksum=%s}",
		m.UUID,
		m.LastSyncedChecksum,
		m.CurrentChecksum,
	)
}

// SyncFilesResponse reports the action the client should take for a file.
type SyncFilesResponse struct {
	UUID   uuid.UUID
	Action SyncAction
}

// String implements the fmt.Stringer interface.
func (m *SyncFilesResponse) String() string {
	return fmt.Sprintf("SyncFilesResponse{uuid=%s, action=%s}",
		m.UUID,
		m.Action,
	)
}

// SyncAction tells the client what it must do to reconcile one file against the server's copy.
type SyncAction int

const (
	// SyncActionUnspecified is the zero value; it must never be intentionally set.
	// Its presence indicates the value was never populated.
	SyncActionUnspecified SyncAction = iota

	// SyncActionOK means the client's copy already matches the server's; no action needed.
	SyncActionOK

	// SyncActionDelete means the file no longer exists on the server; the client should delete its local copy.
	SyncActionDelete

	// SyncActionUpload means the client's copy is newer than the server's; it should upload the file with the same UUID.
	SyncActionUpload

	// SyncActionDownload means the server's copy is newer than the client's; it should download the file.
	SyncActionDownload

	// SyncActionConflict means both the client's and the server's copies changed independently since they last agreed,
	// or the client's copy changed and the file no longer exists on the server;
	// the client must resolve the conflict before syncing.
	SyncActionConflict
)

// String implements the fmt.Stringer interface.
func (m SyncAction) String() string {
	switch m {
	case SyncActionOK:
		return "OK"
	case SyncActionDelete:
		return "Delete"
	case SyncActionUpload:
		return "Upload"
	case SyncActionDownload:
		return "Download"
	case SyncActionConflict:
		return "Conflict"
	default:
		return "Unspecified"
	}
}
