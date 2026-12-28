package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"iter"
	"time"
	"uuid"

	"github.com/neatplatform/mint/database/pg"
	"github.com/neatplatform/mint/grace"
	"github.com/neatplatform/mint/health"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"grpc-service/internal/client"

	filev1 "grpc-service/gen/file/v1"
)

const (
	cleanupTimeout    = 5 * time.Second
	maxUploadSize     = 1024 * 1024
	downloadChunkSize = 64 * 1024
)

// fileService implements filev1.FileServiceServer.
type fileService struct {
	filev1.UnimplementedFileServiceServer

	metadataClient metadataClient
	contentClient  contentClient
}

type (
	// metadataClient stores and retrieves file metadata.
	// It allows the client to be mocked in unit tests.
	metadataClient interface {
		grace.Client
		health.Checker

		Create(context.Context, *client.FileMetadataInput) (*filev1.FileMetadata, error)
		Get(context.Context, uuid.UUID) (*filev1.FileMetadata, error)
		List(context.Context, pg.PageOptions) ([]*filev1.FileMetadata, error)
		Update(context.Context, uuid.UUID, string, *client.FileMetadataInput) (*filev1.FileMetadata, error)
		Delete(context.Context, uuid.UUID) error
	}

	// contentClient stores and retrieves file contents.
	// It allows the client to be mocked in unit tests.
	contentClient interface {
		grace.Client
		health.Checker

		Put(ctx context.Context, id uuid.UUID, contentType string, content []byte) error
		Get(ctx context.Context, id uuid.UUID) (io.ReadCloser, error)
	}
)

// NewFileService creates a new file service backed by the given clients.
// The clients must be connected before the service handles requests.
func NewFileService(metadataClient *client.MetadataClient, contentClient *client.ContentClient) filev1.FileServiceServer {
	return &fileService{
		metadataClient: metadataClient,
		contentClient:  contentClient,
	}
}

// GetFileMetadata returns the metadata of a single file, without its content.
func (s *fileService) GetFileMetadata(ctx context.Context, req *filev1.GetFileMetadataRequest) (*filev1.GetFileMetadataResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "GetFileMetadataRequest cannot be nil")
	}

	id, err := uuid.Parse(req.FileUuid)
	if err != nil {
		return nil, status.Error(
			codes.InvalidArgument,
			fmt.Sprintf("GetFileMetadataRequest file_uuid is invalid: %s", err),
		)
	}

	meta, err := s.metadataClient.Get(ctx, id)
	if err != nil {
		if errors.Is(err, pg.ErrNotFound) {
			return nil, status.Error(
				codes.NotFound,
				fmt.Sprintf("file not found: %s", id),
			)
		}
		return nil, fmt.Errorf("cannot get file metadata: %w", err)
	}

	return &filev1.GetFileMetadataResponse{
		Metadata: meta,
	}, nil
}

// UploadFile receives a single file from the client stream and returns its metadata as stored.
// It creates a new file, or replaces an existing one if the upload metadata has a file UUID.
func (s *fileService) UploadFile(stream grpc.ClientStreamingServer[filev1.UploadFileRequest, filev1.UploadFileResponse]) error {
	reqs := uploadRequestIter(stream)
	meta, content, err := receiveUpload(reqs)
	if err != nil {
		return err
	}

	checksum := sha256.Sum256(content)
	in := &client.FileMetadataInput{
		Name:        meta.Name,
		ContentType: meta.ContentType,
		Size:        int64(len(content)),
		Checksum:    hex.EncodeToString(checksum[:]),
	}

	var resp *filev1.UploadFileResponse

	// An empty UUID means the client did not specify an existing file.
	if meta.FileUuid == "" {
		resp, err = s.createFile(stream.Context(), in, content)
	} else {
		id, parseErr := uuid.Parse(meta.FileUuid)
		if parseErr != nil {
			return status.Error(
				codes.InvalidArgument,
				fmt.Sprintf("UploadFileMetadata file_uuid is invalid: %s", parseErr),
			)
		}

		resp, err = s.replaceFile(stream.Context(), id, meta.LastSyncedChecksumSha256, in, content)
	}

	if err != nil {
		return err
	}

	return stream.SendAndClose(resp)
}

// uploadRequestIter returns an iterator over the requests received from the stream.
// It ends when the client closes its side of the stream, or after yielding the first error.
func uploadRequestIter(stream grpc.ClientStreamingServer[filev1.UploadFileRequest, filev1.UploadFileResponse]) iter.Seq2[*filev1.UploadFileRequest, error] {
	return func(yield func(*filev1.UploadFileRequest, error) bool) {
		for {
			req, err := stream.Recv()
			if errors.Is(err, io.EOF) {
				return
			}

			if err != nil {
				yield(nil, err)
				return
			}

			if !yield(req, nil) {
				return
			}
		}
	}
}

// receiveUpload reads a whole upload into memory and returns its metadata and content.
func receiveUpload(reqs iter.Seq2[*filev1.UploadFileRequest, error]) (*filev1.UploadFileMetadata, []byte, error) {
	var meta *filev1.UploadFileMetadata
	var content []byte

	for req, err := range reqs {
		if err != nil {
			return nil, nil, err
		}

		if meta == nil {
			if req.GetMetadata() == nil {
				msg := "invalid upload: first message must carry metadata"
				return nil, nil, status.Error(codes.InvalidArgument, msg)
			}

			if req.GetMetadata().SizeBytes > maxUploadSize {
				msg := fmt.Sprintf("file too large: exceeds the %d bytes limit", maxUploadSize)
				return nil, nil, status.Error(codes.ResourceExhausted, msg)
			}

			meta = req.GetMetadata()
			continue
		}

		if req.GetChunk() == nil {
			msg := "invalid upload: subsequent messages must carry a chunk"
			return nil, nil, status.Error(codes.InvalidArgument, msg)
		}

		n := int64(len(content))

		if req.GetChunk().Offset != n {
			msg := fmt.Sprintf("invalid upload: expected chunk at offset %d", n)
			return nil, nil, status.Error(codes.InvalidArgument, msg)
		}

		if int64(len(req.GetChunk().Data)) > meta.SizeBytes-n {
			msg := fmt.Sprintf("invalid upload: content exceeds the declared size of %d bytes", meta.SizeBytes)
			return nil, nil, status.Error(codes.InvalidArgument, msg)
		}

		content = append(content, req.GetChunk().Data...)
	}

	if meta == nil {
		msg := "invalid upload: no message received"
		return nil, nil, status.Error(codes.InvalidArgument, msg)
	}

	if n := int64(len(content)); n != meta.SizeBytes {
		msg := fmt.Sprintf("invalid upload: did not receive the declared size of %d bytes", meta.SizeBytes)
		return nil, nil, status.Error(codes.InvalidArgument, msg)
	}

	return meta, content, nil
}

// createFile stores a new file, and deletes its metadata if storing the content fails.
func (s *fileService) createFile(ctx context.Context, in *client.FileMetadataInput, content []byte) (*filev1.UploadFileResponse, error) {
	// The metadata is created first, since the client assigns the UUID.
	created, err := s.metadataClient.Create(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("cannot upload file: %w", err)
	}

	id, err := uuid.Parse(created.Uuid)
	if err != nil {
		return nil, fmt.Errorf("cannot upload file: FileMetadata uuid is invalid: %w", err)
	}

	if err := s.contentClient.Put(ctx, id, created.ContentType, content); err != nil {
		// The metadata must be removed even if the request is already canceled.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()

		deleteErr := s.metadataClient.Delete(ctx, id)

		return nil, fmt.Errorf("cannot upload file: %w", errors.Join(err, deleteErr))
	}

	return &filev1.UploadFileResponse{
		Metadata: created,
	}, nil
}

// replaceFile overwrites an existing file, provided that its checksum still equals lastSyncedChecksum.
func (s *fileService) replaceFile(ctx context.Context, uuid uuid.UUID, lastSyncedChecksum string, in *client.FileMetadataInput, content []byte) (*filev1.UploadFileResponse, error) {
	curr, err := s.metadataClient.Get(ctx, uuid)
	if err != nil {
		if errors.Is(err, pg.ErrNotFound) {
			msg := fmt.Sprintf("file not found: %s", uuid)
			return nil, status.Error(codes.NotFound, msg)
		}
		return nil, fmt.Errorf("cannot upload file: %w", err)
	}

	if curr.ChecksumSha256 != lastSyncedChecksum {
		return nil, status.Error(
			codes.Aborted,
			fmt.Sprintf("file changed since last sync: %s", uuid),
		)
	}

	// The file may have changed since the check above, so the client rechecks the checksum on update.
	// Update metadata first, so an upload that loses a race fails before overwriting the content.
	updated, err := s.metadataClient.Update(ctx, uuid, lastSyncedChecksum, in)
	if err != nil {
		// The file was changed or deleted after it was read above.
		if errors.Is(err, pg.ErrNotFound) {
			return nil, status.Error(
				codes.Aborted,
				fmt.Sprintf("file changed since last sync: %s", uuid),
			)
		}
		return nil, fmt.Errorf("cannot upload file: %w", err)
	}

	if err := s.contentClient.Put(ctx, uuid, updated.ContentType, content); err != nil {
		// The metadata must be restored even if the request is already canceled.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()

		_, updateErr := s.metadataClient.Update(ctx, uuid, in.Checksum, &client.FileMetadataInput{
			Name:        curr.Name,
			ContentType: curr.ContentType,
			Size:        curr.SizeBytes,
			Checksum:    curr.ChecksumSha256,
		})

		return nil, fmt.Errorf("cannot upload file: %w", errors.Join(err, updateErr))
	}

	return &filev1.UploadFileResponse{
		Metadata: updated,
	}, nil
}

// DownloadFile streams a single file to the client: first its metadata, then its content in chunks.
func (s *fileService) DownloadFile(req *filev1.DownloadFileRequest, stream grpc.ServerStreamingServer[filev1.DownloadFileResponse]) error {
	if req == nil {
		return status.Error(codes.InvalidArgument, "DownloadFileRequest cannot be nil")
	}

	id, err := uuid.Parse(req.FileUuid)
	if err != nil {
		return status.Error(
			codes.InvalidArgument,
			fmt.Sprintf("DownloadFileRequest file_uuid is invalid: %s", err),
		)
	}

	for resp, err := range s.downloadResponseIter(stream.Context(), id) {
		if err != nil {
			return err
		}

		if err := stream.Send(resp); err != nil {
			return err
		}
	}

	return nil
}

func (s *fileService) downloadResponseIter(ctx context.Context, uuid uuid.UUID) iter.Seq2[*filev1.DownloadFileResponse, error] {
	return func(yield func(*filev1.DownloadFileResponse, error) bool) {
		meta, err := s.metadataClient.Get(ctx, uuid)
		if err != nil {
			if errors.Is(err, pg.ErrNotFound) {
				yield(nil, status.Error(codes.NotFound, fmt.Sprintf("file not found: %s", uuid)))
				return
			}

			yield(nil, fmt.Errorf("cannot download file: %w", err))
			return
		}

		// Open the content before sending the metadata,
		// so that if it is missing, the client gets an error and no partial response.
		content, err := s.contentClient.Get(ctx, uuid)
		if err != nil {
			yield(nil, fmt.Errorf("cannot download file: %w", err))
			return
		}

		defer func() {
			_ = content.Close()
		}()

		resp := &filev1.DownloadFileResponse{
			Data: &filev1.DownloadFileResponse_Metadata{
				Metadata: meta,
			},
		}

		if !yield(resp, nil) {
			return
		}

		for offset := int64(0); offset < meta.SizeBytes; {
			// Every chunk needs its own buffer, since gRPC may use a message after it is sent.
			data := make([]byte, min(downloadChunkSize, meta.SizeBytes-offset))

			if _, err := io.ReadFull(content, data); err != nil {
				yield(nil, fmt.Errorf("cannot download file: cannot read file content %s: %w", meta.Uuid, err))
				return
			}

			resp := &filev1.DownloadFileResponse{
				Data: &filev1.DownloadFileResponse_Chunk{
					Chunk: &filev1.FileChunk{
						Data:   data,
						Offset: offset,
					},
				},
			}

			if !yield(resp, nil) {
				return
			}

			offset += int64(len(data))
		}
	}
}

// SyncFiles tells the client how to reconcile each of its local files with the server's copy.
func (s *fileService) SyncFiles(stream grpc.BidiStreamingServer[filev1.SyncFilesRequest, filev1.SyncFilesResponse]) error {
	for {
		req, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		if req == nil {
			return status.Error(codes.InvalidArgument, "SyncFilesRequest cannot be nil")
		}

		id, err := uuid.Parse(req.FileUuid)
		if err != nil {
			return status.Error(
				codes.InvalidArgument,
				fmt.Sprintf("SyncFilesRequest file_uuid is invalid: %s", err),
			)
		}

		changed := req.CurrentChecksumSha256 != req.LastSyncedChecksumSha256

		resp := &filev1.SyncFilesResponse{
			FileUuid: id.String(),
		}

		meta, err := s.metadataClient.Get(stream.Context(), id)
		if err != nil {
			if !errors.Is(err, pg.ErrNotFound) {
				return fmt.Errorf("cannot sync file: %w", err)
			}

			// Deleting a changed copy would lose the client's changes.
			resp.Action = filev1.SyncFilesResponse_ACTION_DELETE
			if changed {
				resp.Action = filev1.SyncFilesResponse_ACTION_CONFLICT
			}
		} else {
			switch {
			// Both copies are the same, even if both changed since the last sync.
			case meta.ChecksumSha256 == req.CurrentChecksumSha256:
				resp.Action = filev1.SyncFilesResponse_ACTION_OK

			// Only the client's copy changed since the last sync.
			case meta.ChecksumSha256 == req.LastSyncedChecksumSha256:
				resp.Action = filev1.SyncFilesResponse_ACTION_UPLOAD

			// Only the server's copy changed since the last sync.
			case !changed:
				resp.Action = filev1.SyncFilesResponse_ACTION_DOWNLOAD

			// Both copies changed since the last sync, and they differ.
			default:
				resp.Action = filev1.SyncFilesResponse_ACTION_CONFLICT
			}
		}

		if err := stream.Send(resp); err != nil {
			return err
		}
	}
}
