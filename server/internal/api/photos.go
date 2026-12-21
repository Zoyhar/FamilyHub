package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/Zoyhar/FamilyHub/server/internal/media"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

const (
	maxPhotoBytes = 4 << 20
	maxThumbBytes = 300 << 10
	maxFieldBytes = 128

	// Photo ids never point to other content, so browsers may keep them.
	photoCacheControl = "private, max-age=31536000, immutable"
)

func (s *Server) UploadPhoto(ctx context.Context, req UploadPhotoRequestObject) (UploadPhotoResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	in := store.PhotoInput{ID: req.PhotoId}
	var full, thumb []byte
	for {
		part, err := req.Body.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, fmt.Errorf("read form: %w", err)
		}
		if err != nil {
			return nil, invalidUpload("unreadable form: " + err.Error())
		}
		name := part.FormName()
		switch name {
		case "photo", "thumb":
			limit := maxPhotoBytes
			if name == "thumb" {
				limit = maxThumbBytes
			}
			data, err := io.ReadAll(io.LimitReader(part, int64(limit)+1))
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", name, err)
			}
			if len(data) > limit {
				return nil, invalidUpload(name + " is too large")
			}
			if !media.IsJPEG(data) {
				return nil, invalidUpload(name + " must be a JPEG image")
			}
			if name == "photo" {
				full = data
			} else {
				thumb = data
			}
		case "itemId", "eventId", "recurrenceId", "width", "height":
			v, err := io.ReadAll(io.LimitReader(part, maxFieldBytes))
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", name, err)
			}
			switch name {
			case "itemId":
				in.ItemID = string(v)
			case "eventId":
				in.EventID = string(v)
			case "recurrenceId":
				in.RecurrenceID = string(v)
			case "width":
				in.Width, _ = strconv.Atoi(string(v)) // a bad number stays 0, which the store rejects
			case "height":
				in.Height, _ = strconv.Atoi(string(v))
			}
		default:
			return nil, invalidUpload("unexpected field " + name)
		}
	}
	if full == nil || thumb == nil {
		return nil, invalidUpload("photo and thumb are required")
	}

	existing, err := s.store.CheckPhotoUpload(ctx, uid, in)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return toUploaded(*existing), nil
	}
	if err := s.media.Put(in.ID, full, thumb); err != nil {
		return nil, err
	}
	p, err := s.store.AddPhoto(ctx, uid, in)
	if err != nil {
		// The id is new, so these files belong to nobody else.
		if rmErr := s.media.Remove(in.ID); rmErr != nil {
			err = errors.Join(err, rmErr)
		}
		return nil, err
	}
	return toUploaded(p), nil
}

func toUploaded(p store.Photo) UploadPhoto200JSONResponse {
	return UploadPhoto200JSONResponse{Id: p.ID, UploadedBy: p.UploadedBy, Width: p.Width, Height: p.Height, CreatedAt: p.CreatedAt}
}

func invalidUpload(msg string) error {
	return &store.InvalidError{Message: msg}
}

func (s *Server) GetPhoto(ctx context.Context, req GetPhotoRequestObject) (GetPhotoResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.CanSeePhoto(ctx, uid, req.PhotoId); err != nil {
		return nil, err
	}
	thumb := req.Params.Size != nil && *req.Params.Size == GetPhotoParamsSizeThumb
	f, size, err := s.media.Get(req.PhotoId, thumb)
	if errors.Is(err, media.ErrNotFound) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	cache := photoCacheControl
	return GetPhoto200ImagejpegResponse{Body: f, ContentLength: size, Headers: GetPhoto200ResponseHeaders{CacheControl: &cache}}, nil
}
