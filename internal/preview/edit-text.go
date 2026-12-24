package preview

import (
	"errors"
	"net/http"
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
	View        string
	Month       string
	Error       string
	Conflict    bool
	Latest      *content.Document
}

const (
	editDraftUnavailable  = "The save could not be confirmed. Your draft is retained below. Copy it somewhere safe and check the server output before retrying."
	editDraftMissing      = "The item was not found. Your draft is retained below. Copy it somewhere safe."
	editDraftReadConflict = "The item changed while it was being read. Your draft is retained below. Copy it somewhere safe and retry to review the latest values."
)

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
	values := r.URL.Query()
	if r.Method == http.MethodPost {
		values = r.PostForm
	}
	view, month, err := workspaceContext(values)
	if err != nil {
		http.Error(w, "Invalid workspace context", http.StatusBadRequest)
		return
	}
	data := textPageData{
		Item: content.Document{Metadata: content.Metadata{ID: id, Title: "Selected item", Type: "Item"}},
		CSRF: current.csrf, Theme: currentTheme(r), View: view, Month: month,
	}
	if r.Method == http.MethodPost {
		data.Title, data.Description, data.Revision = r.PostForm.Get("title"), r.PostForm.Get("description"), r.PostForm.Get("revision")
	}
	s.contentMu.RLock()
	item, version, err := content.ReadPlanning(s.root, id)
	s.contentMu.RUnlock()
	if errors.Is(err, content.ErrItemNotFound) {
		if r.Method == http.MethodPost {
			data.Error = editDraftMissing
			s.renderStatus(w, http.StatusNotFound, "edit-text.html", data)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	if errors.Is(err, content.ErrConflict) {
		if r.Method == http.MethodPost {
			data.Error = editDraftReadConflict
			s.renderStatus(w, http.StatusConflict, "edit-text.html", data)
		} else {
			http.Error(w, "The item changed while it was being read. Please try again.", http.StatusConflict)
		}
		return
	}
	if err != nil {
		if r.Method == http.MethodPost {
			s.log.Printf("read item text: %v", err)
			data.Error = contentErrorNotice(err, editDraftUnavailable)
			s.renderStatus(w, http.StatusInternalServerError, "edit-text.html", data)
		} else {
			s.internalError(w, "read item text", err)
		}
		return
	}
	data.Item = item
	if r.Method == http.MethodGet {
		data.Title, data.Description, data.Revision = item.Title, item.Description, version
		s.render(w, "edit-text.html", data)
		return
	}
	description := data.Description
	if data.Revision == version && normalizeFormNewlines(description) == normalizeFormNewlines(item.Description) {
		description = item.Description
	}
	s.contentMu.Lock()
	err = s.writeContentLocked(func() error {
		return content.UpdateText(s.root, id, data.Revision, data.Title, description)
	})
	s.contentMu.Unlock()
	s.backupUncertainMutation(err)
	switch {
	case isSafeContentError(err, content.ErrConflict):
		s.contentMu.RLock()
		latest, revision, readErr := content.ReadPlanning(s.root, id)
		s.contentMu.RUnlock()
		if readErr != nil {
			s.log.Printf("read latest text for conflict resolution: %v", readErr)
			data.Error = contentErrorNotice(readErr, editDraftUnavailable)
			s.renderStatus(w, http.StatusInternalServerError, "edit-text.html", data)
			return
		}
		data.Latest, data.Revision = &latest, revision
		data.Error = "This item changed since you opened it. Your draft was not saved. Review the latest values below, merge your changes, then save the reviewed result."
		data.Conflict = true
		s.renderStatus(w, http.StatusConflict, "edit-text.html", data)
	case isSafeContentError(err, content.ErrInvalidItem):
		data.Error = strings.TrimPrefix(err.Error(), content.ErrInvalidItem.Error()+": ")
		s.renderStatus(w, http.StatusBadRequest, "edit-text.html", data)
	case isSafeContentError(err, content.ErrItemNotFound):
		data.Error = editDraftMissing
		s.renderStatus(w, http.StatusNotFound, "edit-text.html", data)
	case err != nil:
		s.log.Printf("save item text: %v", err)
		data.Error = contentErrorNotice(err, editDraftUnavailable)
		s.renderStatus(w, http.StatusInternalServerError, "edit-text.html", data)
	default:
		http.Redirect(w, r, workspaceURL(view, id, month), http.StatusSeeOther)
	}
}

func normalizeFormNewlines(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
}
