// Package file implements the gRPC handler for the file service in layered architecture.
// It converts between protobuf messages and domain models, delegates to the file controller,
// and maps controller errors to gRPC status codes.
package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	filev1 "grpc-service-layered/gen/file/v1"
	filecontroller "grpc-service-layered/internal/controller/file"
	fileconvert "grpc-service-layered/internal/convert/file"
	filemodel "grpc-service-layered/internal/model/file"
)

// Handler is the gRPC server interface for the file service.
type Handler = filev1.FileServiceServer

// handler implements the Handler interface.
type handler struct {
	filev1.UnimplementedFileServiceServer

	fileController filecontroller.Controller
}

// New creates a new gRPC handler for the file service.
func New(fileController filecontroller.Controller) Handler {
	return &handler{
		fileController: fileController,
	}
}

func (h *handler) GetFileMetadata(ctx context.Context, req *filev1.GetFileMetadataRequest) (*filev1.GetFileMetadataResponse, error) {
	domainReq, err := fileconvert.GetFileMetadataRequestProtoToModel(req)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	domainResp, err := h.fileController.GetFileMetadata(ctx, domainReq)
	if err != nil {
		if errors.Is(err, filecontroller.ErrNotFound) {
			return nil, status.Error(codes.NotFound, err.Error())
		}

		return nil, fmt.Errorf("cannot get file metadata: %w", err)
	}

	resp, err := fileconvert.GetFileMetadataResponseModelToProto(domainResp)
	if err != nil {
		return nil, fmt.Errorf("cannot convert file metadata response: %w", err)
	}

	return resp, nil
}

func (h *handler) UploadFile(s grpc.ClientStreamingServer[filev1.UploadFileRequest, filev1.UploadFileResponse]) error {
	domainResp, err := h.fileController.UploadFile(s.Context(), uploadRequestIter(s))
	if err != nil {
		if errors.Is(err, filecontroller.ErrNotFound) {
			return status.Error(codes.NotFound, err.Error())
		}

		if errors.Is(err, filecontroller.ErrInvalidUpload) {
			return status.Error(codes.InvalidArgument, err.Error())
		}

		if errors.Is(err, filecontroller.ErrFileTooLarge) {
			return status.Error(codes.ResourceExhausted, err.Error())
		}

		if errors.Is(err, filecontroller.ErrConflict) {
			return status.Error(codes.Aborted, err.Error())
		}

		return fmt.Errorf("cannot upload file: %w", err)
	}

	resp, err := fileconvert.UploadFileResponseModelToProto(domainResp)
	if err != nil {
		return fmt.Errorf("cannot convert upload response: %w", err)
	}

	return s.SendAndClose(resp)
}

func uploadRequestIter(s grpc.ClientStreamingServer[filev1.UploadFileRequest, filev1.UploadFileResponse]) iter.Seq2[*filemodel.UploadFileRequest, error] {
	return func(yield func(*filemodel.UploadFileRequest, error) bool) {
		for {
			req, err := s.Recv()
			if errors.Is(err, io.EOF) {
				return
			}

			if err != nil {
				yield(nil, err)
				return
			}

			domainReq, err := fileconvert.UploadFileRequestProtoToModel(req)
			if err != nil {
				yield(nil, status.Error(codes.InvalidArgument, err.Error()))
				return
			}

			if !yield(domainReq, nil) {
				return
			}
		}
	}
}

func (h *handler) DownloadFile(req *filev1.DownloadFileRequest, s grpc.ServerStreamingServer[filev1.DownloadFileResponse]) error {
	domainReq, err := fileconvert.DownloadFileRequestProtoToModel(req)
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}

	for domainResp, err := range h.fileController.DownloadFile(s.Context(), domainReq) {
		if err != nil {
			if errors.Is(err, filecontroller.ErrNotFound) {
				return status.Error(codes.NotFound, err.Error())
			}

			return fmt.Errorf("cannot download file: %w", err)
		}

		resp, err := fileconvert.DownloadFileResponseModelToProto(domainResp)
		if err != nil {
			return fmt.Errorf("cannot convert download response: %w", err)
		}

		if err := s.Send(resp); err != nil {
			return err
		}
	}

	return nil
}

func (h *handler) SyncFiles(s grpc.BidiStreamingServer[filev1.SyncFilesRequest, filev1.SyncFilesResponse]) error {
	for {
		req, err := s.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		domainReq, err := fileconvert.SyncFilesRequestProtoToModel(req)
		if err != nil {
			return status.Error(codes.InvalidArgument, err.Error())
		}

		domainResp, err := h.fileController.SyncFiles(s.Context(), domainReq)
		if err != nil {
			return fmt.Errorf("cannot sync file: %w", err)
		}

		resp, err := fileconvert.SyncFilesResponseModelToProto(domainResp)
		if err != nil {
			return fmt.Errorf("cannot convert sync response: %w", err)
		}

		if err := s.Send(resp); err != nil {
			return err
		}
	}
}
