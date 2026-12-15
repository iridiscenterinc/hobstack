package web

import (
	"net/http"

	"hobstack/internal/gallery"
)

// SetGallery enables the community gallery (the mods it lists); dataDir is the app's data folder (~/.hobstack).
func (s *Server) SetGallery(dataDir string) {
	s.gallery = gallery.New(dataDir)
}

// getGallery: GET -> {index: {schema, generated, mods}, status}. 503 when SetGallery was not called (tests),
// 502 when the index cannot be read and there is no saved copy.
func (s *Server) getGallery(w http.ResponseWriter, r *http.Request) {
	if s.gallery == nil {
		writeErr(w, http.StatusServiceUnavailable, "the gallery is not available")
		return
	}
	idx, status, err := s.gallery.Index(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if idx.Mods == nil {
		idx.Mods = []gallery.IndexEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"index": idx, "status": status})
}
