package preview

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
)

//go:embed templates/*.html static/*.css static/*.js
var assets embed.FS

const (
	sessionCookiePrefix = "fir_preview_session_"
	loginCookiePrefix   = "fir_preview_login_"
	themeCookie         = "fir_preview_theme"
	sessionAge          = 8 * time.Hour
)

type session struct {
	csrf    string
	expires time.Time
}

// Server is an authenticated project preview for loopback use.
type Server struct {
	root        string
	host        string
	sessionName string
	loginName   string
	codeHash    [32]byte
	log         *log.Logger
	templates   *template.Template
	css         []byte
	js          []byte
	mu          sync.Mutex
	contentMu   sync.RWMutex
	sessions    map[string]session
	attempts    []time.Time
}

type pageData struct {
	Project     content.Document
	Selected    content.Document
	Items       []content.Document
	Comments    []pageComment
	Attachments []content.Document
	AddOptions  []childOption
	CSRF        string
	Theme       string
	View        string
	Board       []boardColumn
}

type treeNodeData struct {
	Document   content.Document
	SelectedID string
}

type boardTask struct {
	content.Document
	ListTitle string
}

type boardColumn struct {
	Status string
	Tasks  []boardTask
}

type pageComment struct {
	content.Document
	CreatedAt time.Time
}

type childOption struct {
	Kind  string
	Label string
}

type newPageData struct {
	ParentID    string
	ParentTitle string
	Kind        string
	Label       string
	Input       content.NewItem
	CSRF        string
	Theme       string
	Error       string
}

type loginData struct {
	CSRF  string
	Error string
	Theme string
}

type editPageData struct {
	Item     content.Document
	Input    content.PlanningFields
	Revision string
	CSRF     string
	Theme    string
	Error    string
	Conflict bool
}

// AccessCode returns a cryptographically random, temporary preview credential.
func AccessCode() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate preview credential: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

// New validates the project and builds a handler restricted to a loopback host.
func New(root, host, code string, logger *log.Logger) (*Server, error) {
	hostname, port, err := net.SplitHostPort(host)
	ip := net.ParseIP(hostname)
	portNumber, portErr := strconv.Atoi(port)
	if err != nil || ip == nil || !ip.IsLoopback() || portErr != nil || portNumber < 1 || portNumber > 65535 {
		return nil, fmt.Errorf("preview host must be a loopback IP and port")
	}
	if len(code) < 32 {
		return nil, fmt.Errorf("preview access code is too short")
	}
	if logger == nil {
		return nil, fmt.Errorf("logger is required")
	}
	if _, err := content.LoadProject(root); err != nil {
		return nil, fmt.Errorf("load project: %w", err)
	}
	templates, err := template.New("").Funcs(template.FuncMap{
		"treeNode": func(document content.Document, selectedID string) treeNodeData {
			return treeNodeData{Document: document, SelectedID: selectedID}
		},
		"visibleChildren": visibleChildren,
		"childOptions":    childOptions,
		"statusLabel":     statusLabel,
		"standardStatus": func(status string) bool {
			return status == "" || status == "open" || status == "in-progress" || status == "done"
		},
		"ifBoardSelected": func(view, id string) string {
			if view == "board" {
				return ""
			}
			return id
		},
	}).ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("load preview templates: %w", err)
	}
	css, err := assets.ReadFile("static/app.css")
	if err != nil {
		return nil, fmt.Errorf("load preview stylesheet: %w", err)
	}
	js, err := assets.ReadFile("static/app.js")
	if err != nil {
		return nil, fmt.Errorf("load preview script: %w", err)
	}
	return &Server{
		root: root, host: host, codeHash: sha256.Sum256([]byte(code)),
		sessionName: sessionCookiePrefix + port, loginName: loginCookiePrefix + port,
		log: logger, templates: templates, css: css, js: js, sessions: make(map[string]session),
	}, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if r.Host != s.host {
		http.Error(w, "Invalid host", http.StatusBadRequest)
		return
	}
	switch r.URL.Path {
	case "/static/app.css":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		if _, err := w.Write(s.css); err != nil {
			s.log.Printf("write stylesheet: %v", err)
		}
	case "/static/app.js":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		if _, err := w.Write(s.js); err != nil {
			s.log.Printf("write script: %v", err)
		}
	case "/login":
		s.login(w, r)
	case "/logout":
		s.logout(w, r)
	case "/theme":
		s.changeTheme(w, r)
	case "/upload":
		s.upload(w, r)
	case "/attachment":
		s.download(w, r)
	case "/new":
		s.newItem(w, r)
	case "/edit-planning":
		s.editPlanning(w, r)
	case "/":
		s.project(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.loginPage(w, r, "")
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		cookie, err := r.Cookie(s.loginName)
		if err != nil || !sameToken(cookie.Value, r.PostForm.Get("csrf")) {
			http.Error(w, "Invalid request", http.StatusForbidden)
			return
		}
		if !s.allowAttempt() {
			http.Error(w, "Too many attempts. Try again in one minute.", http.StatusTooManyRequests)
			return
		}
		hash := sha256.Sum256([]byte(r.PostForm.Get("code")))
		if subtle.ConstantTimeCompare(hash[:], s.codeHash[:]) != 1 {
			s.loginPage(w, r, "Incorrect access code.")
			return
		}
		id, err := AccessCode()
		if err != nil {
			s.internalError(w, "create session", err)
			return
		}
		csrf, err := AccessCode()
		if err != nil {
			s.internalError(w, "create session token", err)
			return
		}
		s.mu.Lock()
		now := time.Now()
		for key, existing := range s.sessions {
			if !now.Before(existing.expires) {
				delete(s.sessions, key)
			}
		}
		s.sessions[id] = session{csrf: csrf, expires: now.Add(sessionAge)}
		s.mu.Unlock()
		setCookie(w, s.sessionName, id, int(sessionAge.Seconds()))
		setCookie(w, s.loginName, "", -1)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request, message string) {
	csrf, err := AccessCode()
	if err != nil {
		s.internalError(w, "create login token", err)
		return
	}
	setCookie(w, s.loginName, csrf, 600)
	s.render(w, "login.html", loginData{CSRF: csrf, Error: message, Theme: currentTheme(r)})
}

func currentTheme(r *http.Request) string {
	cookie, err := r.Cookie(themeCookie)
	if err == nil && (cookie.Value == "light" || cookie.Value == "dark") {
		return cookie.Value
	}
	return "system"
}

func (s *Server) changeTheme(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	_, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !sameToken(current.csrf, r.PostForm.Get("csrf")) {
		http.Error(w, "Invalid request", http.StatusForbidden)
		return
	}
	theme := r.PostForm.Get("theme")
	if theme != "light" && theme != "dark" && theme != "system" {
		http.Error(w, "Invalid theme", http.StatusBadRequest)
		return
	}
	id := r.PostForm.Get("id")
	if len(id) > 64 {
		http.Error(w, "Invalid item", http.StatusBadRequest)
		return
	}
	view := r.PostForm.Get("view")
	if view != "" && view != "board" {
		http.Error(w, "Invalid view", http.StatusBadRequest)
		return
	}
	if theme == "system" {
		setCookie(w, themeCookie, "", -1)
	} else {
		setCookie(w, themeCookie, theme, 365*24*60*60)
	}
	location := "/"
	if id != "" {
		location += "?id=" + url.QueryEscape(id)
	} else if view == "board" {
		location += "?view=board"
	}
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func (s *Server) allowAttempt() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-time.Minute)
	kept := s.attempts[:0]
	for _, attempt := range s.attempts {
		if attempt.After(cutoff) {
			kept = append(kept, attempt)
		}
	}
	s.attempts = kept
	if len(s.attempts) >= 10 {
		return false
	}
	s.attempts = append(s.attempts, time.Now())
	return true
}

func (s *Server) currentSession(r *http.Request) (string, session, bool) {
	cookie, err := r.Cookie(s.sessionName)
	if err != nil {
		return "", session{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.sessions[cookie.Value]
	if !ok {
		return "", session{}, false
	}
	if !time.Now().Before(current.expires) {
		delete(s.sessions, cookie.Value)
		return "", session{}, false
	}
	return cookie.Value, current, true
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	id, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !sameToken(current.csrf, r.PostForm.Get("csrf")) {
		http.Error(w, "Invalid request", http.StatusForbidden)
		return
	}
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
	setCookie(w, s.sessionName, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) project(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	_, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.contentMu.RLock()
	defer s.contentMu.RUnlock()
	project, err := content.LoadProject(s.root)
	if err != nil {
		s.internalError(w, "load project", err)
		return
	}
	selected := &project
	view := r.URL.Query().Get("view")
	if view != "" && view != "board" {
		http.NotFound(w, r)
		return
	}
	if id := r.URL.Query().Get("id"); id != "" {
		if view != "" {
			http.NotFound(w, r)
			return
		}
		selected = findDocument(&project, id)
		if selected == nil || selected.Type == "comment" || selected.Type == "attachment" {
			http.NotFound(w, r)
			return
		}
	}
	data := pageData{Project: project, Selected: *selected, CSRF: current.csrf, Theme: currentTheme(r), AddOptions: childOptions(selected.Type), View: view}
	if view == "board" {
		data.Board = buildBoard(project)
	}
	for _, child := range selected.Children {
		if child.Type == "comment" {
			created, err := time.Parse(time.RFC3339, child.Created)
			if err != nil {
				s.internalError(w, "read comment date", err)
				return
			}
			data.Comments = append(data.Comments, pageComment{Document: child, CreatedAt: created})
		} else if child.Type == "attachment" {
			data.Attachments = append(data.Attachments, child)
		} else {
			data.Items = append(data.Items, child)
		}
	}
	sort.SliceStable(data.Comments, func(i, j int) bool {
		return data.Comments[i].CreatedAt.Before(data.Comments[j].CreatedAt)
	})
	s.render(w, "project.html", data)
}

func visibleChildren(document content.Document) []content.Document {
	var children []content.Document
	for _, child := range document.Children {
		if child.Type != "comment" && child.Type != "attachment" {
			children = append(children, child)
		}
	}
	return children
}

func statusLabel(status string) string {
	switch status {
	case "":
		return "Not set"
	case "open":
		return "Open"
	case "in-progress":
		return "In progress"
	case "done":
		return "Done"
	default:
		return status
	}
}

func buildBoard(project content.Document) []boardColumn {
	groups := make(map[string][]boardTask)
	var collect func(content.Document, string)
	collect = func(document content.Document, listTitle string) {
		if document.Type == "list" {
			listTitle = document.Title
		}
		if document.Type == "task" {
			status := strings.TrimSpace(document.Status)
			groups[status] = append(groups[status], boardTask{Document: document, ListTitle: listTitle})
		}
		for _, child := range document.Children {
			collect(child, listTitle)
		}
	}
	collect(project, "")
	statuses := make([]string, 0, len(groups))
	for status := range groups {
		statuses = append(statuses, status)
	}
	rank := func(status string) int {
		switch status {
		case "open":
			return 0
		case "in-progress":
			return 1
		case "done":
			return 2
		case "":
			return 4
		default:
			return 3
		}
	}
	sort.Slice(statuses, func(i, j int) bool {
		if rank(statuses[i]) != rank(statuses[j]) {
			return rank(statuses[i]) < rank(statuses[j])
		}
		return statuses[i] < statuses[j]
	})
	columns := make([]boardColumn, 0, len(statuses))
	for _, status := range statuses {
		label := statusLabel(status)
		if status == "" {
			label = "No status set"
		}
		columns = append(columns, boardColumn{Status: label, Tasks: groups[status]})
	}
	return columns
}

func childOptions(parentType string) []childOption {
	var options []childOption
	for _, kind := range content.AllowedChildren(parentType) {
		label := map[string]string{
			"epic": "Epic", "feature": "Feature", "list": "Task list",
			"task": "Task", "milestone": "Milestone", "event": "Event",
		}[kind]
		if kind == "task" && parentType == "task" {
			label = "Subtask"
		}
		options = append(options, childOption{Kind: kind, Label: label})
	}
	return options
}

func (s *Server) newItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		methodNotAllowed(w, "GET, POST")
		return
	}
	_, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	var parentID, kind string
	var input content.NewItem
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
		parentID, kind = r.PostForm.Get("parent"), r.PostForm.Get("kind")
		input = content.NewItem{
			Type: kind, Title: r.PostForm.Get("title"), Description: r.PostForm.Get("description"),
			Start: strings.TrimSpace(r.PostForm.Get("start")), Due: strings.TrimSpace(r.PostForm.Get("due")),
			End:    strings.TrimSpace(r.PostForm.Get("end")),
			Status: r.PostForm.Get("status"), StatusProvided: r.PostForm.Has("status"), Priority: r.PostForm.Get("priority"), Severity: r.PostForm.Get("severity"),
			PlannedStart: strings.TrimSpace(r.PostForm.Get("planned_start")), PlannedFinish: strings.TrimSpace(r.PostForm.Get("planned_finish")),
		}
	} else {
		parentID, kind = r.URL.Query().Get("parent"), r.URL.Query().Get("kind")
		input.Type, input.Status = kind, "open"
	}
	s.contentMu.RLock()
	project, err := content.LoadProject(s.root)
	s.contentMu.RUnlock()
	if err != nil {
		s.internalError(w, "load project", err)
		return
	}
	parent := findDocument(&project, parentID)
	if parent == nil || parent.Type == "comment" || parent.Type == "attachment" {
		http.NotFound(w, r)
		return
	}
	label := ""
	for _, option := range childOptions(parent.Type) {
		if option.Kind == kind {
			label = option.Label
			break
		}
	}
	if label == "" {
		http.Error(w, "This item type cannot be created here", http.StatusBadRequest)
		return
	}
	data := newPageData{
		ParentID: parent.ID, ParentTitle: parent.Title, Kind: kind, Label: label,
		Input: input, CSRF: current.csrf, Theme: currentTheme(r),
	}
	if r.Method == http.MethodGet {
		s.render(w, "new.html", data)
		return
	}
	s.contentMu.Lock()
	id, err := content.CreateItem(s.root, parentID, input)
	s.contentMu.Unlock()
	if errors.Is(err, content.ErrInvalidItem) {
		data.Error = strings.TrimPrefix(err.Error(), content.ErrInvalidItem.Error()+": ")
		s.renderStatus(w, http.StatusBadRequest, "new.html", data)
		return
	}
	if errors.Is(err, content.ErrItemNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.internalError(w, "create item", err)
		return
	}
	http.Redirect(w, r, "/?id="+url.QueryEscape(id), http.StatusSeeOther)
}

func (s *Server) editPlanning(w http.ResponseWriter, r *http.Request) {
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
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid form", http.StatusBadRequest)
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
		s.internalError(w, "read item for editing", err)
		return
	}
	data := editPageData{
		Item: item, Revision: version, CSRF: current.csrf, Theme: currentTheme(r),
		Input: content.PlanningFields{Status: item.Status, Priority: item.Priority, Severity: item.Severity,
			PlannedStart: item.PlannedStart, PlannedFinish: item.PlannedFinish},
	}
	if r.Method == http.MethodGet {
		s.render(w, "edit-planning.html", data)
		return
	}
	data.Revision = r.PostForm.Get("revision")
	data.Input = content.PlanningFields{
		Status: r.PostForm.Get("status"), Priority: r.PostForm.Get("priority"), Severity: r.PostForm.Get("severity"),
		PlannedStart: strings.TrimSpace(r.PostForm.Get("planned_start")), PlannedFinish: strings.TrimSpace(r.PostForm.Get("planned_finish")),
	}
	s.contentMu.Lock()
	err = content.UpdatePlanning(s.root, id, data.Revision, data.Input)
	s.contentMu.Unlock()
	if errors.Is(err, content.ErrConflict) {
		data.Error = "This item changed since you opened it. Your changes were not saved. Copy your entries, then reload the latest values."
		data.Conflict = true
		s.renderStatus(w, http.StatusConflict, "edit-planning.html", data)
		return
	}
	if errors.Is(err, content.ErrInvalidItem) {
		data.Error = strings.TrimPrefix(err.Error(), content.ErrInvalidItem.Error()+": ")
		s.renderStatus(w, http.StatusBadRequest, "edit-planning.html", data)
		return
	}
	if errors.Is(err, content.ErrItemNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.internalError(w, "update item planning", err)
		return
	}
	http.Redirect(w, r, "/?id="+url.QueryEscape(id), http.StatusSeeOther)
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	_, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, content.MaxAttachmentSize+(64<<10))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Attachment exceeds 10 MiB", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "Invalid upload", http.StatusBadRequest)
		}
		return
	}
	defer func() {
		if err := r.MultipartForm.RemoveAll(); err != nil {
			s.log.Printf("clean up upload temporary files: %v", err)
		}
	}()
	if !sameToken(current.csrf, r.PostForm.Get("csrf")) {
		http.Error(w, "Invalid request", http.StatusForbidden)
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		http.Error(w, "Select one file", http.StatusBadRequest)
		return
	}
	file, err := files[0].Open()
	if err != nil {
		s.internalError(w, "open upload", err)
		return
	}
	defer file.Close()
	s.contentMu.Lock()
	_, err = content.AddAttachment(s.root, r.PostForm.Get("id"), files[0].Filename, file)
	s.contentMu.Unlock()
	if err != nil {
		switch {
		case errors.Is(err, content.ErrAttachmentTooLarge):
			http.Error(w, "Attachment exceeds 10 MiB", http.StatusRequestEntityTooLarge)
		case errors.Is(err, content.ErrInvalidFilename):
			http.Error(w, "Invalid filename", http.StatusBadRequest)
		case errors.Is(err, content.ErrItemNotFound):
			http.NotFound(w, r)
		default:
			s.internalError(w, "save attachment", err)
		}
		return
	}
	http.Redirect(w, r, "/?id="+url.QueryEscape(r.PostForm.Get("id")), http.StatusSeeOther)
}

func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if _, _, ok := s.currentSession(r); !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.contentMu.RLock()
	file, name, size, err := content.OpenAttachment(s.root, r.URL.Query().Get("id"))
	s.contentMu.RUnlock()
	if errors.Is(err, content.ErrItemNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.internalError(w, "open attachment", err)
		return
	}
	defer file.Close()
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": name})
	if disposition == "" {
		s.internalError(w, "format attachment filename", errors.New("invalid filename"))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	if _, err := io.CopyN(w, file, size); err != nil {
		s.log.Printf("send attachment: %v", err)
	}
}

func findDocument(document *content.Document, id string) *content.Document {
	if document.ID == id {
		return document
	}
	for i := range document.Children {
		if found := findDocument(&document.Children[i], id); found != nil {
			return found
		}
	}
	return nil
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	s.renderStatus(w, http.StatusOK, name, data)
}

func (s *Server) renderStatus(w http.ResponseWriter, status int, name string, data any) {
	// Render before sending headers so template errors do not produce partial pages.
	var output strings.Builder
	if err := s.templates.ExecuteTemplate(&output, name, data); err != nil {
		s.internalError(w, "render page", err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := io.WriteString(w, output.String()); err != nil {
		s.log.Printf("write page: %v", err)
	}
}

func (s *Server) internalError(w http.ResponseWriter, operation string, err error) {
	s.log.Printf("%s: %v", operation, err)
	http.Error(w, "The preview could not read or display the project. Check the server output.", http.StatusInternalServerError)
}

func sameToken(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: maxAge,
	})
}

func methodNotAllowed(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
}
