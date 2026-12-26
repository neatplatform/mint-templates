// Package file provides functions to convert between wire protocol models and domain models.
package file

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"uuid"

	"google.golang.org/protobuf/types/known/timestamppb"

	filev1 "grpc-service-layered/gen/file/v1"
	filemodel "grpc-service-layered/internal/model/file"
)

func FileMetadataModelToProto(m *filemodel.FileMetadata) (*filev1.FileMetadata, error) {
	if m == nil {
		return nil, errors.New("FileMetadata cannot be nil")
	}

	if m.UUID == uuid.Nil() {
		return nil, errors.New("FileMetadata UUID is required")
	}

	if m.Name == "" {
		return nil, errors.New("FileMetadata Name is required")
	}

	if m.ContentType == "" {
		return nil, errors.New("FileMetadata ContentType is required")
	}

	if m.Size <= 0 {
		return nil, errors.New("FileMetadata Size must be greater than zero")
	}

	if m.Checksum == "" {
		return nil, errors.New("FileMetadata Checksum is required")
	}

	if m.CreatedAt.IsZero() {
		return nil, errors.New("FileMetadata CreatedAt is required")
	}

	if m.UpdatedAt.IsZero() {
		return nil, errors.New("FileMetadata UpdatedAt is required")
	}

	return &filev1.FileMetadata{
		Uuid:           m.UUID.String(),
		Name:           m.Name,
		ContentType:    m.ContentType,
		SizeBytes:      m.Size,
		ChecksumSha256: m.Checksum,
		CreatedAt:      timestamppb.New(m.CreatedAt),
		UpdatedAt:      timestamppb.New(m.UpdatedAt),
	}, nil
}

func FileChunkProtoToModel(m *filev1.FileChunk) (*filemodel.FileChunk, error) {
	if m == nil {
		return nil, errors.New("FileChunk cannot be nil")
	}

	if len(m.Data) == 0 {
		return nil, errors.New("FileChunk data cannot be empty")
	}

	if m.Offset < 0 {
		return nil, errors.New("FileChunk offset must be non-negative")
	}

	return &filemodel.FileChunk{
		Data:   m.Data,
		Offset: m.Offset,
	}, nil
}

func FileChunkModelToProto(m *filemodel.FileChunk) (*filev1.FileChunk, error) {
	if m == nil {
		return nil, errors.New("FileChunk cannot be nil")
	}

	if len(m.Data) == 0 {
		return nil, errors.New("FileChunk data cannot be empty")
	}

	if m.Offset < 0 {
		return nil, errors.New("FileChunk offset must be non-negative")
	}

	return &filev1.FileChunk{
		Data:   m.Data,
		Offset: m.Offset,
	}, nil
}

func GetFileMetadataRequestProtoToModel(m *filev1.GetFileMetadataRequest) (*filemodel.GetFileMetadataRequest, error) {
	if m == nil {
		return nil, errors.New("GetFileMetadataRequest cannot be nil")
	}

	if m.FileUuid == "" {
		return nil, errors.New("GetFileMetadataRequest file_uuid is required")
	}

	uuid, err := uuid.Parse(m.FileUuid)
	if err != nil {
		return nil, fmt.Errorf("GetFileMetadataRequest file_uuid is invalid: %w", err)
	}

	return &filemodel.GetFileMetadataRequest{
		UUID: uuid,
	}, nil
}

func GetFileMetadataResponseModelToProto(m *filemodel.GetFileMetadataResponse) (*filev1.GetFileMetadataResponse, error) {
	if m == nil {
		return nil, errors.New("GetFileMetadataResponse cannot be nil")
	}

	metadata, err := FileMetadataModelToProto(&m.Metadata)
	if err != nil {
		return nil, err
	}

	return &filev1.GetFileMetadataResponse{
		Metadata: metadata,
	}, nil
}

func UploadFileRequestProtoToModel(m *filev1.UploadFileRequest) (*filemodel.UploadFileRequest, error) {
	if m == nil {
		return nil, errors.New("UploadFileRequest cannot be nil")
	}

	if metadata := m.GetMetadata(); metadata != nil {
		metadataModel, err := UploadFileMetadataProtoToModel(metadata)
		if err != nil {
			return nil, err
		}

		return &filemodel.UploadFileRequest{
			Metadata: metadataModel,
		}, nil
	}

	if chunk := m.GetChunk(); chunk != nil {
		chunkModel, err := FileChunkProtoToModel(chunk)
		if err != nil {
			return nil, err
		}

		return &filemodel.UploadFileRequest{
			Chunk: chunkModel,
		}, nil
	}

	return nil, errors.New("UploadFileRequest must have either metadata or chunk set")
}

func UploadFileMetadataProtoToModel(m *filev1.UploadFileMetadata) (*filemodel.UploadFileMetadata, error) {
	if m == nil {
		return nil, errors.New("UploadFileMetadata cannot be nil")
	}

	if m.Name == "" {
		return nil, errors.New("UploadFileMetadata name is required")
	}

	if m.ContentType == "" {
		return nil, errors.New("UploadFileMetadata content_type is required")
	}

	if m.SizeBytes <= 0 {
		return nil, errors.New("UploadFileMetadata size_bytes must be greater than zero")
	}

	metadata := &filemodel.UploadFileMetadata{
		Name:        m.Name,
		ContentType: m.ContentType,
		Size:        m.SizeBytes,
	}

	// Without a UUID, the upload creates a new file.
	if m.FileUuid == "" {
		if m.LastSyncedChecksumSha256 != "" {
			return nil, errors.New("UploadFileMetadata last_synced_checksum_sha256 requires file_uuid")
		}

		return metadata, nil
	}

	id, err := uuid.Parse(m.FileUuid)
	if err != nil {
		return nil, fmt.Errorf("UploadFileMetadata file_uuid is invalid: %w", err)
	}

	// The nil UUID would be mistaken for a new file.
	if id == uuid.Nil() {
		return nil, errors.New("UploadFileMetadata file_uuid cannot be the nil UUID")
	}

	if m.LastSyncedChecksumSha256 == "" {
		return nil, errors.New("UploadFileMetadata last_synced_checksum_sha256 is required with file_uuid")
	}

	checksum, err := normalizeChecksum(m.LastSyncedChecksumSha256)
	if err != nil {
		return nil, fmt.Errorf("UploadFileMetadata last_synced_checksum_sha256 is invalid: %w", err)
	}

	metadata.UUID = id
	metadata.LastSyncedChecksum = checksum

	return metadata, nil
}

func UploadFileResponseModelToProto(m *filemodel.UploadFileResponse) (*filev1.UploadFileResponse, error) {
	if m == nil {
		return nil, errors.New("UploadFileResponse cannot be nil")
	}

	metadata, err := FileMetadataModelToProto(&m.Metadata)
	if err != nil {
		return nil, err
	}

	return &filev1.UploadFileResponse{
		Metadata: metadata,
	}, nil
}

func DownloadFileRequestProtoToModel(m *filev1.DownloadFileRequest) (*filemodel.DownloadFileRequest, error) {
	if m == nil {
		return nil, errors.New("DownloadFileRequest cannot be nil")
	}

	if m.FileUuid == "" {
		return nil, errors.New("DownloadFileRequest file_uuid is required")
	}

	uuid, err := uuid.Parse(m.FileUuid)
	if err != nil {
		return nil, fmt.Errorf("DownloadFileRequest file_uuid is invalid: %w", err)
	}

	return &filemodel.DownloadFileRequest{
		UUID: uuid,
	}, nil
}

func DownloadFileResponseModelToProto(m *filemodel.DownloadFileResponse) (*filev1.DownloadFileResponse, error) {
	if m == nil {
		return nil, errors.New("DownloadFileResponse cannot be nil")
	}

	if m.Metadata != nil {
		metadata, err := FileMetadataModelToProto(m.Metadata)
		if err != nil {
			return nil, err
		}

		return &filev1.DownloadFileResponse{
			Data: &filev1.DownloadFileResponse_Metadata{
				Metadata: metadata,
			},
		}, nil
	}

	if m.Chunk != nil {
		chunk, err := FileChunkModelToProto(m.Chunk)
		if err != nil {
			return nil, err
		}

		return &filev1.DownloadFileResponse{
			Data: &filev1.DownloadFileResponse_Chunk{
				Chunk: chunk,
			},
		}, nil
	}

	return nil, errors.New("DownloadFileResponse must have either metadata or chunk set")
}

func SyncFilesRequestProtoToModel(m *filev1.SyncFilesRequest) (*filemodel.SyncFilesRequest, error) {
	if m == nil {
		return nil, errors.New("SyncFilesRequest cannot be nil")
	}

	if m.FileUuid == "" {
		return nil, errors.New("SyncFilesRequest file_uuid is required")
	}

	uuid, err := uuid.Parse(m.FileUuid)
	if err != nil {
		return nil, fmt.Errorf("SyncFilesRequest file_uuid is invalid: %w", err)
	}

	if m.LastSyncedChecksumSha256 == "" {
		return nil, errors.New("SyncFilesRequest last_synced_checksum_sha256 is required")
	}

	if m.CurrentChecksumSha256 == "" {
		return nil, errors.New("SyncFilesRequest current_checksum_sha256 is required")
	}

	lastSyncedChecksum, err := normalizeChecksum(m.LastSyncedChecksumSha256)
	if err != nil {
		return nil, fmt.Errorf("SyncFilesRequest last_synced_checksum_sha256 is invalid: %w", err)
	}

	currentChecksum, err := normalizeChecksum(m.CurrentChecksumSha256)
	if err != nil {
		return nil, fmt.Errorf("SyncFilesRequest current_checksum_sha256 is invalid: %w", err)
	}

	return &filemodel.SyncFilesRequest{
		UUID:               uuid,
		LastSyncedChecksum: lastSyncedChecksum,
		CurrentChecksum:    currentChecksum,
	}, nil
}

func SyncFilesResponseModelToProto(m *filemodel.SyncFilesResponse) (*filev1.SyncFilesResponse, error) {
	if m == nil {
		return nil, errors.New("SyncFilesResponse cannot be nil")
	}

	if m.UUID == uuid.Nil() {
		return nil, errors.New("SyncFilesResponse UUID is required")
	}

	return &filev1.SyncFilesResponse{
		FileUuid: m.UUID.String(),
		Action:   SyncActionModelToProto(m.Action),
	}, nil
}

func SyncActionModelToProto(m filemodel.SyncAction) filev1.SyncFilesResponse_Action {
	switch m {
	case filemodel.SyncActionOK:
		return filev1.SyncFilesResponse_ACTION_OK
	case filemodel.SyncActionDelete:
		return filev1.SyncFilesResponse_ACTION_DELETE
	case filemodel.SyncActionUpload:
		return filev1.SyncFilesResponse_ACTION_UPLOAD
	case filemodel.SyncActionDownload:
		return filev1.SyncFilesResponse_ACTION_DOWNLOAD
	case filemodel.SyncActionConflict:
		return filev1.SyncFilesResponse_ACTION_CONFLICT
	default:
		return filev1.SyncFilesResponse_ACTION_UNSPECIFIED
	}
}

// normalizeChecksum validates a hex-encoded SHA-256 checksum and returns it in lowercase,
// the form in which the server stores and compares checksums.
func normalizeChecksum(s string) (string, error) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != sha256.Size {
		return "", errors.New("must be a hex-encoded SHA-256 checksum")
	}

	return hex.EncodeToString(b), nil
}
