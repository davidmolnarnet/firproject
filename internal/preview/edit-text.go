package preview

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/davidmolnarnet/firproject/internal/content"
)

type textPageData struct {
	Item        content.Document
	Title       string
	Description string
	Revision    string
	CSRF        string
	Theme       string
	Error       string
	Conflict    bool
	Latest      *content.Document
}

func (s *Server) editText(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		methodNotAllowed(w, "GET, POST")
		return
	}
	_, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	id := r.URL.Query().Get("id")
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 3*content.MaxDescriptionBytes+(8<<10))
		if err := r.ParseForm(); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "Form is too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "Invalid form", http.StatusBadRequest)
			}
			return
		}
		if !sameToken(current.csrf, r.PostForm.Get("csrf")) {
			http.Error(w, "Invalid request", http.StatusForbidden)
			return
		}
		id = r.PostForm.Get("id")
	}
	s.contentMu.RLock()
	item, version, err := content.ReadPlanning(s.root, id)
	s.contentMu.RUnlock()
	if errors.Is(err, content.ErrItemNotFound) {
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, content.ErrConflict) {
		http.Error(w, "The item changed while it was being read. Please try again.", http.StatusConflict)
		return
	}
	if err != nil {
		s.internalError(w, "read item text", err)
		return
	}
	data := textPageData{
		Item: item, Title: item.Title, Description: item.Description, Revision: version,
		CSRF: current.csrf, Theme: currentTheme(r),
	}
	if r.Method == http.MethodGet {
		s.render(w, "edit-text.html", data)
		return
	}
	data.Title, data.Description, data.Revision = r.PostForm.Get("title"), r.PostForm.Get("description"), r.PostForm.Get("revision")
	s.contentMu.Lock()
	err = content.UpdateText(s.root, id, data.Revision, data.Title, data.Description)
	s.contentMu.Unlock()
	switch {
	case errors.Is(err, content.ErrConflict):
		s.contentMu.RLock()
		latest, revision, readErr := content.ReadPlanning(s.root, id)
		s.contentMu.RUnlock()
		if readErr != nil {
			s.internalError(w, "read latest text for conflict resolution", readErr)
			return
		}
		data.Latest, data.Revision = &latest, revision
		data.Error = "This item changed since you opened it. Your draft was not saved. Review the latest values below, merge your changes, then save the reviewed result."
		data.Conflict = true
		s.renderStatus(w, http.StatusConflict, "edit-text.html", data)
	case errors.Is(err, content.ErrInvalidItem):
		data.Error = strings.TrimPrefix(err.Error(), content.ErrInvalidItem.Error()+": ")
		s.renderStatus(w, http.StatusBadRequest, "edit-text.html", data)
	case errors.Is(err, content.ErrItemNotFound):
		http.NotFound(w, r)
	case err != nil:
		s.internalError(w, "save item text", err)
	default:
		http.Redirect(w, r, "/?id="+url.QueryEscape(id), http.StatusSeeOther)
	}
}
