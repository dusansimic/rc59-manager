package api

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
)

// MaxImportBytes is the size limit of an uploaded database.
const MaxImportBytes = 100 << 20

// dbHandlers mounts GET /db/export and POST /db/import.
func dbHandlers(mux *http.ServeMux, store *db.Store, kr *keyring.Keyring) {
	mux.HandleFunc("GET /db/export", func(w http.ResponseWriter, r *http.Request) {
		name := "rc59-" + time.Now().Format("20060102-150405") + ".db"
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		w.Header().Set("Cache-Control", "no-store")
		if err := store.Export(r.Context(), w); err != nil {
			slog.Error("db export", "err", err)
			// Headers may be sent already; the download is then cut short.
			http.Error(w, "export failed", http.StatusInternalServerError)
		}
	})
	mux.HandleFunc("POST /db/import", func(w http.ResponseWriter, r *http.Request) {
		// The multipart framing needs a little more than the file.
		r.Body = http.MaxBytesReader(w, r.Body, MaxImportBytes+(1<<20))
		mr, err := r.MultipartReader()
		if err != nil {
			http.Error(w, "expected a multipart upload with the field \"file\"", http.StatusBadRequest)
			return
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				http.Error(w, "missing field \"file\"", http.StatusBadRequest)
				return
			}
			if err != nil {
				importErr(w, err)
				return
			}
			if part.FormName() != "file" {
				continue
			}
			if err := store.Import(r.Context(), part); err != nil {
				importErr(w, err)
				return
			}
			// The accounts of the new database are different ones.
			kr.LockAll()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
	})
}

func importErr(w http.ResponseWriter, err error) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.Is(err, db.ErrBusy):
		http.Error(w, "a job is running; try again when it is finished", http.StatusConflict)
	case errors.Is(err, db.ErrInvalidImport):
		http.Error(w, fmt.Sprint("invalid database file: ", err), http.StatusBadRequest)
	case errors.As(err, &tooBig):
		http.Error(w, "file is too large (limit 100 MB)", http.StatusRequestEntityTooLarge)
	default:
		slog.Error("db import", "err", err)
		http.Error(w, "import failed", http.StatusInternalServerError)
	}
}
