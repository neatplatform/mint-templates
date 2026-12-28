// Package file implements the business logic for managing files.
package file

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

	"grpc-service-layered/internal/client/content"
	"grpc-service-layered/internal/store/metadata"

	filemodel "grpc-service-layered/internal/model/file"
)

const (
	cleanupTimeout    = 5 * time.Second
	maxUploadSize     = 1024 * 1024
	downloadChunkSize = 64 * 1024
)

var (
	// ErrNotFound is returned when the requested file does not exist.
	ErrNotFound = errors.New("file not found")

	// ErrInvalidUpload is returned when the messages of an upload do not form a valid file.
	ErrInvalidUpload = errors.New("invalid upload")

	// ErrFileTooLarge is returned when an upload exceeds the maximum file size.
	ErrFileTooLarge = errors.New("file too large")

	// ErrConflict is returned when the server's copy of a file has changed since the client last synced it.
	ErrConflict = errors.New("file changed since last sync")
)

// Controller is the interface for managing files.
type Controller interface {
	// GetFileMetadata returns the metadata of a single file.
	GetFileMetadata(context.Context, *filemodel.GetFileMetadataRequest) (*filemodel.GetFileMetadataResponse, error)

	// UploadFile stores a single file received as a sequence of messages.
	// The first message must carry the metadata, and every following message must carry the next chunk of the content.
	// An error yielded by the sequence aborts the upload, and nothing is stored.
	//
	// If the metadata carries a UUID, the upload replaces that file instead of creating a new one.
	// It fails with ErrConflict if the server's copy has changed since the client last synced it.
	UploadFile(context.Context, iter.Seq2[*filemodel.UploadFileRequest, error]) (*filemodel.UploadFileResponse, error)

	// DownloadFile returns a single file as a sequence of messages.
	// The first message carries the metadata, and every following message carries the next chunk of the content.
	// The sequence ends after the first error it yields.
	DownloadFile(context.Context, *filemodel.DownloadFileRequest) iter.Seq2[*filemodel.DownloadFileResponse, error]

	// SyncFiles compares the client's copy of a single file with the server's copy,
	// and returns the action the client should take to reconcile the two.
	//
	// If the file does not exist on the server, the action is to delete the client's copy,
	// or a conflict if that copy has changed since the last sync.
	// A file changed on both sides since the last sync is reported as a conflict, not as an error.
	SyncFiles(context.Context, *filemodel.SyncFilesRequest) (*filemodel.SyncFilesResponse, error)
}

// controller implements the Controller interface.
type controller struct {
	metadataStore metadata.Store
	contentClient content.Client
}

// New creates a new controller for managing files.
func New(metadataStore metadata.Store, contentClient content.Client) Controller {
	return &controller{
		metadataStore: metadataStore,
		contentClient: contentClient,
	}
}

func (c *controller) GetFileMetadata(ctx context.Context, req *filemodel.GetFileMetadataRequest) (*filemodel.GetFileMetadataResponse, error) {
	meta, err := c.metadataStore.Get(ctx, req.UUID)
	if err != nil {
		if errors.Is(err, pg.ErrNotFound) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, req.UUID)
		}
		return nil, err
	}

	return &filemodel.GetFileMetadataResponse{
		Metadata: *meta,
	}, nil
}

func (c *controller) UploadFile(ctx context.Context, reqs iter.Seq2[*filemodel.UploadFileRequest, error]) (*filemodel.UploadFileResponse, error) {
	meta, content, err := receiveUpload(reqs)
	if err != nil {
		return nil, err
	}

	checksum := sha256.Sum256(content)
	in := &metadata.FileMetadataInput{
		Name:        meta.Name,
		ContentType: meta.ContentType,
		Size:        int64(len(content)),
		Checksum:    hex.EncodeToString(checksum[:]),
	}

	// A nil UUID means the client did not specify an existing file.
	if meta.UUID == uuid.Nil() {
		return c.createFile(ctx, in, content)
	} else {
		return c.replaceFile(ctx, meta.UUID, meta.LastSyncedChecksum, in, content)
	}
}

func receiveUpload(reqs iter.Seq2[*filemodel.UploadFileRequest, error]) (*filemodel.UploadFileMetadata, []byte, error) {
	var meta *filemodel.UploadFileMetadata
	var content []byte

	for req, err := range reqs {
		if err != nil {
			return nil, nil, err
		}

		if meta == nil {
			if req.Metadata == nil {
				return nil, nil, fmt.Errorf("%w: first message must carry metadata", ErrInvalidUpload)
			}

			if req.Metadata.Size > maxUploadSize {
				return nil, nil, fmt.Errorf("%w: exceeds the %d bytes limit", ErrFileTooLarge, maxUploadSize)
			}

			meta = req.Metadata
			continue
		}

		if req.Chunk == nil {
			return nil, nil, fmt.Errorf("%w: subsequent messages must carry a chunk", ErrInvalidUpload)
		}

		n := int64(len(content))

		if req.Chunk.Offset != n {
			return nil, nil, fmt.Errorf("%w: expected chunk at offset %d", ErrInvalidUpload, n)
		}

		if int64(len(req.Chunk.Data)) > meta.Size-n {
			return nil, nil, fmt.Errorf("%w: content exceeds the declared size of %d bytes", ErrInvalidUpload, meta.Size)
		}

		content = append(content, req.Chunk.Data...)
	}

	if meta == nil {
		return nil, nil, fmt.Errorf("%w: no message received", ErrInvalidUpload)
	}

	if n := int64(len(content)); n != meta.Size {
		return nil, nil, fmt.Errorf("%w: did not receive the declared size of %d bytes", ErrInvalidUpload, meta.Size)
	}

	return meta, content, nil
}

// createFile stores a new file, and deletes its metadata if storing the content fails.
func (c *controller) createFile(ctx context.Context, in *metadata.FileMetadataInput, content []byte) (*filemodel.UploadFileResponse, error) {
	// The metadata is created first, since the store assigns the UUID.
	created, err := c.metadataStore.Create(ctx, in)
	if err != nil {
		return nil, err
	}

	if err := c.contentClient.Put(ctx, created.UUID, created.ContentType, content); err != nil {
		// The metadata must be removed even if the request is already canceled.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()

		deleteErr := c.metadataStore.Delete(ctx, created.UUID)

		return nil, errors.Join(err, deleteErr)
	}

	return &filemodel.UploadFileResponse{
		Metadata: *created,
	}, nil
}

// replaceFile overwrites an existing file, provided that its checksum still equals lastSyncedChecksum.
func (c *controller) replaceFile(ctx context.Context, id uuid.UUID, lastSyncedChecksum string, in *metadata.FileMetadataInput, content []byte) (*filemodel.UploadFileResponse, error) {
	curr, err := c.metadataStore.Get(ctx, id)
	if err != nil {
		if errors.Is(err, pg.ErrNotFound) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return nil, err
	}

	if curr.Checksum != lastSyncedChecksum {
		return nil, fmt.Errorf("%w: %s", ErrConflict, id)
	}

	// The file may have changed since the check above, so the store rechecks the checksum on update.
	// Update metadata first, so an upload that loses a race fails before overwriting the content.
	updated, err := c.metadataStore.Update(ctx, id, lastSyncedChecksum, in)
	if err != nil {
		// The file was changed or deleted after it was read above.
		if errors.Is(err, pg.ErrNotFound) {
			return nil, fmt.Errorf("%w: %s", ErrConflict, id)
		}
		return nil, err
	}

	if err := c.contentClient.Put(ctx, id, updated.ContentType, content); err != nil {
		// The metadata must be restored even if the request is already canceled.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()

		_, updateErr := c.metadataStore.Update(ctx, id, in.Checksum, &metadata.FileMetadataInput{
			Name:        curr.Name,
			ContentType: curr.ContentType,
			Size:        curr.Size,
			Checksum:    curr.Checksum,
		})

		return nil, errors.Join(err, updateErr)
	}

	return &filemodel.UploadFileResponse{
		Metadata: *updated,
	}, nil
}

func (c *controller) DownloadFile(ctx context.Context, req *filemodel.DownloadFileRequest) iter.Seq2[*filemodel.DownloadFileResponse, error] {
	return func(yield func(*filemodel.DownloadFileResponse, error) bool) {
		meta, err := c.metadataStore.Get(ctx, req.UUID)
		if err != nil {
			if errors.Is(err, pg.ErrNotFound) {
				yield(nil, fmt.Errorf("%w: %s", ErrNotFound, req.UUID))
				return
			}

			yield(nil, err)
			return
		}

		// Open the content before sending the metadata,
		// so that if it is missing, the client gets an error and no partial response.
		content, err := c.contentClient.Get(ctx, req.UUID)
		if err != nil {
			yield(nil, err)
			return
		}

		defer func() {
			_ = content.Close()
		}()

		resp := &filemodel.DownloadFileResponse{
			Metadata: meta,
		}

		if !yield(resp, nil) {
			return
		}

		for offset := int64(0); offset < meta.Size; {
			// Every chunk needs its own buffer, since gRPC may use a message after it is sent.
			data := make([]byte, min(downloadChunkSize, meta.Size-offset))

			if _, err := io.ReadFull(content, data); err != nil {
				yield(nil, fmt.Errorf("cannot read file content %s: %w", meta.UUID, err))
				return
			}

			resp := &filemodel.DownloadFileResponse{
				Chunk: &filemodel.FileChunk{
					Data:   data,
					Offset: offset,
				},
			}

			if !yield(resp, nil) {
				return
			}

			offset += int64(len(data))
		}
	}
}

func (c *controller) SyncFiles(ctx context.Context, req *filemodel.SyncFilesRequest) (*filemodel.SyncFilesResponse, error) {
	changed := req.CurrentChecksum != req.LastSyncedChecksum

	resp := &filemodel.SyncFilesResponse{
		UUID: req.UUID,
	}

	meta, err := c.metadataStore.Get(ctx, req.UUID)
	if err != nil {
		if !errors.Is(err, pg.ErrNotFound) {
			return nil, err
		}

		// Deleting a changed copy would lose the client's changes.
		resp.Action = filemodel.SyncActionDelete
		if changed {
			resp.Action = filemodel.SyncActionConflict
		}

		return resp, nil
	}

	switch {
	// Both copies are the same, even if both changed since the last sync.
	case meta.Checksum == req.CurrentChecksum:
		resp.Action = filemodel.SyncActionOK

	// Only the client's copy changed since the last sync.
	case meta.Checksum == req.LastSyncedChecksum:
		resp.Action = filemodel.SyncActionUpload

	// Only the server's copy changed since the last sync.
	case !changed:
		resp.Action = filemodel.SyncActionDownload

	// Both copies changed since the last sync, and they differ.
	default:
		resp.Action = filemodel.SyncActionConflict
	}

	return resp, nil
}
