package server

import (
	"bytes"
	"net/http"
	"time"

	"github.com/heph2/lorebound-print-studio/backend/internal/registration"
)

func (s *Server) registrationFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	data, err := registration.ReadFile(r.PathValue("id"), name)
	if err != nil {
		failure(w, errNotFound)
		return
	}
	if name == "reference.pdf" {
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `inline; filename="silhouette-a4-reference.pdf"`)
	} else {
		w.Header().Set("Content-Type", "image/png")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}
