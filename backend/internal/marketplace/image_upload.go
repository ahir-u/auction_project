package marketplace

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/image/riff"
	_ "golang.org/x/image/webp"
)

const (
	maxImages     = 5
	maxImageBytes = 5 << 20
	maxImageSide  = 4096
	maxPixels     = 12_000_000
)

var (
	invalidImage    = &problem{Status: 415, Code: "invalid_image", Message: "Choose a valid still JPEG, PNG, or WebP image."}
	imageDimensions = &problem{Status: 422, Code: "image_dimensions", Message: "Images must be at most 4096 pixels on either side and 12 megapixels."}
	imageTooLarge   = &problem{Status: 413, Code: "image_too_large", Message: "Images must be at most 5 MiB."}
	imageLimit      = &problem{Status: 409, Code: "image_limit", Message: "A listing can have at most five images."}
)

func readUpload(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	badForm := invalid("Send one image file in the multipart field named image.")
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, badForm
	}

	const maxMultipartBytes = maxImageBytes + 64*1024
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMultipartBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, bodyTooLarge
		}
		return nil, badForm
	}
	form := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	part, err := form.NextRawPart()
	if err != nil || part.FormName() != "image" || part.FileName() == "" {
		return nil, badForm
	}
	data, err := io.ReadAll(io.LimitReader(part, maxImageBytes+1))
	if err != nil {
		return nil, badForm
	}
	if len(data) > maxImageBytes {
		return nil, imageTooLarge
	}
	if _, err := form.NextRawPart(); err != io.EOF {
		return nil, badForm
	}
	return data, nil
}

func validateImage(data []byte) (storage.Format, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", invalidImage
	}
	kind := storage.Format(format)
	switch kind {
	case storage.PNG, storage.JPEG, storage.WebP:
	default:
		return "", invalidImage
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxImageSide ||
		config.Height > maxImageSide || config.Width*config.Height > maxPixels {
		return "", imageDimensions
	}
	if (kind == storage.WebP && !validWebPContainer(data)) || (kind == storage.PNG && !validPNGContainer(data)) {
		return "", invalidImage
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		return "", invalidImage
	}
	return kind, nil
}

func validPNGContainer(data []byte) bool {
	for remaining := data[8:]; len(remaining) >= 12; {
		chunkSize := uint64(binary.BigEndian.Uint32(remaining[:4])) + 12
		if chunkSize > uint64(len(remaining)) {
			return false
		}
		switch string(remaining[4:8]) {
		case "acTL", "fcTL", "fdAT":
			return false
		case "IEND":
			return chunkSize == 12 && chunkSize == uint64(len(remaining))
		}
		remaining = remaining[chunkSize:]
	}
	return false
}

func validWebPContainer(data []byte) bool {
	reader := bytes.NewReader(data)
	_, chunks, err := riff.NewReader(reader)
	if err != nil {
		return false
	}
	for {
		chunk, _, _, err := chunks.Next()
		if err != nil {
			return err == io.EOF && reader.Len() == 0
		}
		if chunk == (riff.FourCC{'A', 'N', 'I', 'M'}) || chunk == (riff.FourCC{'A', 'N', 'M', 'F'}) {
			return false
		}
	}
}

func (s *Service) uploadImage(w http.ResponseWriter, r *http.Request) {
	listingID, err := pathID(r, "id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	ctx := r.Context()
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	case <-ctx.Done():
		writeFailure(w, r, ctx.Err())
		return
	}
	data, err := readUpload(w, r)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	format, err := validateImage(data)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(ctx)
	uploaded, err := s.saveImage(ctx, user, listingID, format, data)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	w.Header().Set("Location", uploaded.URL)
	writeJSON(w, http.StatusCreated, uploaded)
}

func (s *Service) saveImage(ctx context.Context, user auth.User, listingID int64, format storage.Format, data []byte) (ListingImage, error) {
	var uploaded ListingImage
	var key string
	attemptedCommit := false
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lockListing(ctx, tx, user, listingID, false); err != nil {
			return err
		}
		current, err := selectImages(ctx, tx, listingID)
		if err != nil {
			return err
		}
		if len(current) >= maxImages {
			return imageLimit
		}
		if len(current) > 0 && current[len(current)-1].DisplayOrder != len(current)-1 {
			if err := compactImages(ctx, tx, listingID); err != nil {
				return err
			}
		}
		key, err = s.files.Save(ctx, format, data)
		if err != nil {
			return err
		}
		uploaded.DisplayOrder = len(current)
		err = tx.QueryRow(ctx, `
			INSERT INTO listing_images (listing_id, storage_key, display_order) VALUES ($1, $2, $3) RETURNING id`,
			listingID, key, uploaded.DisplayOrder).Scan(&uploaded.ID)
		attemptedCommit = err == nil
		return err
	})
	if err != nil {
		// A lost COMMIT acknowledgement can leave the row committed, so retain the file when the outcome is unknown.
		if key != "" && (!attemptedCommit || commitRolledBack(err)) {
			s.cleanupFile(key)
		}
		return ListingImage{}, err
	}
	uploaded.setURL()
	return uploaded, nil
}

func commitRolledBack(err error) bool {
	if errors.Is(err, pgx.ErrTxCommitRollback) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.SeverityUnlocalized == "ERROR" &&
		!strings.HasPrefix(pgErr.Code, "08") && pgErr.Code != "40003"
}
