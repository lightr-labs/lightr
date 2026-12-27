package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"engine/core"
	"engine/crypto"
	"engine/files"
)

func (s *Server) listMounts(w http.ResponseWriter, r *http.Request) {
	svcID := r.URL.Query().Get("service_id")
	if svcID != "" {
		if _, ok := s.requireServiceAccess(w, r, svcID, "viewer"); !ok {
			return
		}
	} else {
		p, _ := currentPrincipal(r.Context())
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "service_id is required")
			return
		}
	}
	list, err := s.d.DB.ListMounts(r.Context(), svcID)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to list mounts", err)
		return
	}
	out := make([]MountDTO, 0, len(list))
	for _, it := range list {
		out = append(out, toMountDTO(it))
	}
	pp := ParsePage(r, 50, map[string]bool{"target_path": true, "kind": true, "created_at": true}, "target_path")
	if pp.Query != "" {
		f := make([]MountDTO, 0, len(out))
		for _, it := range out {
			if strings.Contains(strings.ToLower(it.TargetPath), pp.Query) {
				f = append(f, it)
			}
		}
		out = f
	}
	sortSlice(out, pp.Order, func(a, b MountDTO) bool {
		switch pp.Sort {
		case "kind":
			return a.Kind < b.Kind
		case "created_at":
			return a.CreatedAt < b.CreatedAt
		default:
			return a.TargetPath < b.TargetPath
		}
	})
	win, meta := SlicePage(out, pp)
	writeJSON(w, http.StatusOK, map[string]any{"mounts": win, "pagination": meta})
}

func (s *Server) createMount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ServiceID  string `json:"service_id"`
		Kind       string `json:"kind"`
		HostPath   string `json:"host_path"`
		TargetPath string `json:"target_path"`
		Readonly   bool   `json:"readonly"`
		Content    string `json:"content"`
		Encrypted  bool   `json:"encrypted"`
		Mode       string `json:"mode"`
	}
	if err := readJSON(w, r, &req); err != nil || req.ServiceID == "" || req.TargetPath == "" {
		writeErr(w, http.StatusBadRequest, "service_id and target_path are required")
		return
	}
	if _, ok := s.requireServiceAccess(w, r, req.ServiceID, "developer"); !ok {
		return
	}
	if strings.ContainsRune(req.TargetPath, ':') || strings.ContainsRune(req.HostPath, ':') {
		writeErr(w, http.StatusBadRequest, "mount paths must not contain colons")
		return
	}
	if s.d.Files == nil {
		writeErr(w, http.StatusServiceUnavailable, "file sandbox unavailable")
		return
	}
	id, _ := crypto.NewID()
	m := &core.Mount{ID: id, ServiceID: req.ServiceID, Kind: req.Kind, HostPath: req.HostPath, TargetPath: req.TargetPath, Readonly: req.Readonly, Encrypted: req.Encrypted, Mode: req.Mode}
	if m.HostPath != "" {
		resolved, err := s.d.Files.Contain(m.HostPath)
		if err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		m.HostPath = resolved
	}
	if m.Kind == "file" {
		if m.HostPath == "" {
			p, err := s.d.Files.Resolve("mounts", filepath.Join(m.ServiceID, id+"_"+filepath.Base(m.TargetPath)))
			if err != nil {
				writeErr(w, http.StatusForbidden, err.Error())
				return
			}
			m.HostPath = p
		}
		if m.Encrypted {
			ct, err := s.d.Cipher.Encrypt(req.Content, crypto.AAD("mounts", "content_enc", id))
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			m.ContentEnc = ct
			m.Mode = "0600"
		} else {
			m.ContentPlain = req.Content
		}
		mode := os.FileMode(0o600)
		if !m.Encrypted && m.Mode != "" {
			parsed, err := files.SafeMode(m.Mode)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			mode = parsed
			m.Mode = files.FormatMode(mode)
		}
		if err := os.MkdirAll(filepath.Dir(m.HostPath), 0o700); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := os.WriteFile(m.HostPath, []byte(req.Content), mode); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := os.Chmod(m.HostPath, mode); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := s.d.DB.CreateMount(r.Context(), m); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, toMountDTO(*m))
}

func (s *Server) deleteMount(w http.ResponseWriter, r *http.Request) {
	m, ok := s.requireMountAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	delResp(w, s.d.DB.DeleteMount(r.Context(), m.ID))
}

func (s *Server) exportMountArchive(w http.ResponseWriter, r *http.Request) {
	m, ok := s.requireMountAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	if m.HostPath == "" {
		writeErr(w, http.StatusBadRequest, "mount has no host_path")
		return
	}
	if s.d.Files == nil {
		writeErr(w, http.StatusServiceUnavailable, "file sandbox unavailable")
		return
	}
	safePath, err := s.d.Files.Contain(m.HostPath)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="mount-`+m.ID+`.tar.gz"`)
	if err := files.StreamTarGz(safePath, w); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func (s *Server) importMountArchive(w http.ResponseWriter, r *http.Request) {
	m, ok := s.requireMountAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	if m.HostPath == "" {
		writeErr(w, http.StatusBadRequest, "mount has no host_path")
		return
	}
	if s.d.Files == nil {
		writeErr(w, http.StatusServiceUnavailable, "file sandbox unavailable")
		return
	}
	safePath, err := s.d.Files.Contain(m.HostPath)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	n, total, err := files.ExtractTarGz(http.MaxBytesReader(w, r.Body, 256<<20), safePath, files.MaxArchiveBytes)
	if errors.Is(err, files.ErrTraversal) {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": n, "bytes": total})
}

func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) {
	out, err := s.d.Files.List(r.URL.Query().Get("root"), r.URL.Query().Get("path"))
	fileErrResp(w, err, map[string]any{"entries": out})
}

func (s *Server) readFile(w http.ResponseWriter, r *http.Request) {
	txt, err := s.d.Files.Read(r.URL.Query().Get("root"), r.URL.Query().Get("path"))
	fileErrResp(w, err, map[string]string{"content": txt})
}

func (s *Server) writeFile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root    string `json:"root"`
		Path    string `json:"path"`
		Content string `json:"content"`
		Mode    string `json:"mode"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	fileErrResp(w, s.d.Files.Write(req.Root, req.Path, req.Content, req.Mode), map[string]bool{"ok": true})
}

func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request) {
	err := s.d.Files.Delete(r.URL.Query().Get("root"), r.URL.Query().Get("path"))
	if errors.Is(err, files.ErrTraversal) {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) chmodFile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root string `json:"root"`
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	fileErrResp(w, s.d.Files.Chmod(req.Root, req.Path, req.Mode), map[string]bool{"ok": true})
}

func fileErrResp(w http.ResponseWriter, err error, okPayload any) {
	if errors.Is(err, files.ErrTraversal) {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, okPayload)
}
