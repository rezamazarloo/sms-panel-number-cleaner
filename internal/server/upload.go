package server

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"number-cleaner/internal/cleaner"
	"number-cleaner/internal/tempfile"
)

var (
	errFileSize  = errors.New("file exceeds the per-file size limit")
	errUpload    = errors.New("expected non-empty file parts named file")
	errExtension = errors.New("supported extensions are .txt, .csv, .xls and .xlsx")
)

func loadUploads(r *http.Request, dir string, maxFileBytes int64, b *cleaner.Batch) error {
	reader, err := r.MultipartReader()
	if err != nil {
		return errUpload
	}
	// Stage the whole batch before parsing any numbers. Original names are
	// used only for the extension, never for a filesystem path.
	var files []cleaner.Upload
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return uploadError(err)
		}
		if len(files) == maxFiles {
			return cleaner.ErrLimit
		}
		if part.FormName() != "file" || part.FileName() == "" {
			return errUpload
		}
		ext := strings.ToLower(filepath.Ext(part.FileName()))
		switch ext {
		case ".csv", ".txt", ".xls", ".xlsx":
		default:
			return errExtension
		}
		f, err := tempfile.New(dir, "upload-")
		if err != nil {
			return err
		}
		// At most maxFiles handles stay open until Load finishes. Close every
		// one on a partial upload, a parse failure or a panic, too.
		defer f.Close()
		// Read one extra byte to distinguish an exact fit from a larger upload,
		// even when the client streams the request without Content-Length.
		n, err := io.Copy(f, io.LimitReader(part, maxFileBytes+1))
		if err != nil {
			return uploadError(err)
		}
		if n > maxFileBytes {
			return errFileSize
		}
		if n == 0 {
			return errUpload
		}
		files = append(files, cleaner.Upload{File: f, Ext: ext, Size: n})
	}
	if len(files) == 0 {
		return errUpload
	}
	// The last multipart boundary can precede an epilogue. Enforce the
	// same body limit for chunked clients even after that boundary.
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return uploadError(err)
	}
	return b.Load(files)
}

func uploadError(err error) error {
	var size *http.MaxBytesError
	var path *os.PathError
	if errors.As(err, &size) || errors.As(err, &path) || errors.Is(err, multipart.ErrMessageTooLarge) {
		return err
	}
	return errUpload
}
