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
	"github.com/davidmolnarnet/firproject/internal/identity"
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
	csrf     string
	expires  time.Time
	userID   string
	role     string
	revision [32]byte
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
	accountPath string
	accounts    *identity.Config
	dummyHash   []byte
	oidc        *oidcAuthentication
	pendingOIDC map[string]oidcAttempt
	backup      *backupState
}

type pageData struct {
	Project      content.Document
	Selected     content.Document
	Items        []content.Document
	Comments     []pageComment
	Attachments  []content.Document
	AddOptions   []childOption
	CSRF         string
	Theme        string
	View         string
	Board        []boardColumn
	Gantt        ganttData
	Calendar     calendarData
	CommentBody  string
	CommentError string
	CanEdit      bool
	Accounts     bool
	UserID       string
	Role         string
	Backup       *backupView
	Time         timeData
	TimeInput    timeInput
	TimeError    string
}

type treeNodeData struct {
	Document   content.Document
	SelectedID string
	CanEdit    bool
}

type boardTask struct {
	content.Document
	ListTitle string
}

type boardColumn struct {
	Status      string
	StatusValue string
	Tasks       []boardTask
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
	CSRF     string
	Error    string
	Theme    string
	Accounts bool
	OIDC     bool
	Local    bool
}

type editPageData struct {
	Item     content.Document
	Input    content.PlanningFields
	Revision string
	CSRF     string
	Theme    string
	Error    string
	Conflict bool
	Latest   *content.Document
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
		"treeNode": func(document content.Document, selectedID string, canEdit bool) treeNodeData {
			return treeNodeData{Document: document, SelectedID: selectedID, CanEdit: canEdit}
		},
		"visibleChildren": visibleChildren,
		"childOptions":    childOptions,
		"statusLabel":     statusLabel,
		"standardStatus": func(status string) bool {
			return status == "" || status == "open" || status == "in-progress" || status == "done"
		},
		"ifBoardSelected": func(view, id string) string {
			if view != "" {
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
	if s.backup != nil && backupMutation(r) {
		response := &backupResponse{ResponseWriter: w}
		w = response
		defer func() {
			if response.status == http.StatusSeeOther && response.Header().Get("Location") != "/login" {
				s.requestBackup()
			}
		}()
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if r.Host != s.host {
		http.Error(w, "Invalid host", http.StatusBadRequest)
		return
	}
	if s.accountPath != "" && r.URL.Path != "/static/app.css" && r.URL.Path != "/static/app.js" {
		var ok bool
		r, ok = s.authorizeAccounts(w, r)
		if !ok {
			return
		}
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
	case "/oidc/login":
		s.oidcLogin(w, r)
	case "/oidc/callback":
		s.oidcCallback(w, r)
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
	case "/edit-text":
		s.editText(w, r)
	case "/move-status":
		s.moveStatus(w, r)
	case "/comment":
		s.addComment(w, r)
	case "/time":
		s.trackTime(w, r)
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
		if config := requestAccounts(r); config != nil {
			user, ok := config.LocalLogin(r.PostForm.Get("username"), r.PostForm.Get("password"), s.dummyHash)
			if !ok {
				s.loginPage(w, r, "Incorrect username or password.")
				return
			}
			s.startSession(w, r, user, config.Revision)
		} else {
			hash := sha256.Sum256([]byte(r.PostForm.Get("code")))
			if subtle.ConstantTimeCompare(hash[:], s.codeHash[:]) != 1 {
				s.loginPage(w, r, "Incorrect access code.")
				return
			}
			s.startSession(w, r, identity.User{}, [32]byte{})
		}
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
	local := false
	if config := requestAccounts(r); config != nil {
		for _, user := range config.Users {
			local = local || (!user.Disabled && user.PasswordHash != "")
		}
	}
	s.render(w, "login.html", loginData{
		CSRF: csrf, Error: message, Theme: currentTheme(r),
		Accounts: s.accountPath != "", OIDC: s.oidc != nil, Local: local,
	})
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
	if view != "" && view != "board" && view != "gantt" && view != "calendar" {
		http.Error(w, "Invalid view", http.StatusBadRequest)
		return
	}
	month := ""
	if view == "calendar" {
		date, err := calendarMonth(r.PostForm.Get("month"), time.Now())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		month = date.Format("2006-01")
	}
	if theme == "system" {
		setCookie(w, themeCookie, "", -1)
	} else {
		setCookie(w, themeCookie, theme, 365*24*60*60)
	}
	location := "/"
	if id != "" {
		location += "?id=" + url.QueryEscape(id)
	} else if view != "" {
		location += "?view=" + view
		if month != "" {
			location += "&month=" + url.QueryEscape(month)
		}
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
	if s.accountPath != "" {
		config := requestAccounts(r)
		if config == nil || current.revision != config.Revision {
			delete(s.sessions, cookie.Value)
			return "", session{}, false
		}
		if _, ok := config.Find(current.userID); !ok {
			delete(s.sessions, cookie.Value)
			return "", session{}, false
		}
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
	s.projectPage(w, r, r.URL.Query().Get("id"), pageData{
		CSRF: current.csrf, Theme: currentTheme(r), View: r.URL.Query().Get("view"),
	}, http.StatusOK)
}

func (s *Server) projectPage(w http.ResponseWriter, r *http.Request, id string, data pageData, status int) {
	_, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	data.CanEdit = current.role == "" || current.role == "editor"
	data.Accounts, data.UserID, data.Role = s.accountPath != "", current.userID, current.role
	data.Backup = s.backupView()
	s.contentMu.RLock()
	defer s.contentMu.RUnlock()
	project, err := content.LoadProject(s.root)
	if err != nil {
		s.internalError(w, "load project", err)
		return
	}
	selected := &project
	view := data.View
	if view != "" && view != "board" && view != "gantt" && view != "calendar" {
		http.NotFound(w, r)
		return
	}
	if id != "" {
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
	data.Project, data.Selected, data.AddOptions = project, *selected, childOptions(selected.Type)
	if view == "" {
		data.Time, err = buildTimeData(project, *selected, current.author(), time.Now())
		if err != nil {
			s.internalError(w, "build tracked time", err)
			return
		}
	}
	if view == "board" {
		data.Board = buildBoard(project)
	} else if view == "gantt" {
		data.Gantt, err = buildGantt(project)
		if err != nil {
			s.internalError(w, "build Gantt timeline", err)
			return
		}
	} else if view == "calendar" {
		month := r.URL.Query().Get("month")
		if _, err := calendarMonth(month, time.Now()); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		data.Calendar, err = buildCalendar(project, month, time.Now())
		if err != nil {
			s.internalError(w, "build calendar", err)
			return
		}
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
	s.renderStatus(w, status, "project.html", data)
}

func (s *Server) addComment(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	_, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 3*content.MaxDescriptionBytes+(8<<10))
	if err := r.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Comment form is too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "Invalid form", http.StatusBadRequest)
		}
		return
	}
	if !sameToken(current.csrf, r.PostForm.Get("csrf")) {
		http.Error(w, "Invalid request", http.StatusForbidden)
		return
	}
	id, body := r.PostForm.Get("id"), r.PostForm.Get("body")
	s.contentMu.Lock()
	commentID, err := content.AddComment(s.root, id, current.author(), body)
	s.contentMu.Unlock()
	if errors.Is(err, content.ErrItemNotFound) {
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, content.ErrInvalidItem) {
		s.projectPage(w, r, id, pageData{
			CSRF: current.csrf, Theme: currentTheme(r), CommentBody: body,
			CommentError: strings.TrimPrefix(err.Error(), content.ErrInvalidItem.Error()+": "),
		}, http.StatusBadRequest)
		return
	}
	if err != nil {
		s.internalError(w, "save comment", err)
		return
	}
	http.Redirect(w, r, "/?id="+url.QueryEscape(id)+"#"+commentID, http.StatusSeeOther)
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
	if len(groups) > 0 {
		for _, status := range []string{"open", "in-progress", "done"} {
			if _, exists := groups[status]; !exists {
				groups[status] = nil
			}
		}
	}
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
		columns = append(columns, boardColumn{Status: label, StatusValue: status, Tasks: groups[status]})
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
		s.contentMu.RLock()
		latest, revision, readErr := content.ReadPlanning(s.root, id)
		s.contentMu.RUnlock()
		if readErr != nil {
			s.internalError(w, "read latest planning for conflict resolution", readErr)
			return
		}
		data.Latest, data.Revision = &latest, revision
		data.Error = "This item changed since you opened it. Your draft was not saved. Review the latest values below, merge your changes, then save the reviewed result."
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

func (s *Server) moveStatus(w http.ResponseWriter, r *http.Request) {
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
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	if !sameToken(current.csrf, r.PostForm.Get("csrf")) {
		http.Error(w, "Invalid request", http.StatusForbidden)
		return
	}
	id := r.PostForm.Get("id")
	status := r.PostForm.Get("status")
	if status != "" && status != "open" && status != "in-progress" && status != "done" {
		http.Error(w, "Invalid status", http.StatusBadRequest)
		return
	}
	s.contentMu.Lock()
	defer s.contentMu.Unlock()
	item, revision, err := content.ReadPlanning(s.root, id)
	if errors.Is(err, content.ErrItemNotFound) {
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, content.ErrConflict) {
		http.Error(w, "The task changed while it was being read. Reload the board and try again.", http.StatusConflict)
		return
	}
	if err != nil {
		s.internalError(w, "read item for status move", err)
		return
	}
	if item.Type != "task" {
		http.Error(w, "Only tasks can be moved on the board", http.StatusBadRequest)
		return
	}
	if r.PostForm.Get("revision") == "" || r.PostForm.Get("revision") != revision {
		http.Error(w, "The task changed since the board was loaded. Reload the board and try again.", http.StatusConflict)
		return
	}
	fields := content.PlanningFields{
		Status: status, Priority: item.Priority, Severity: item.Severity,
		PlannedStart: item.PlannedStart, PlannedFinish: item.PlannedFinish,
	}
	if err := content.UpdatePlanning(s.root, id, revision, fields); errors.Is(err, content.ErrConflict) {
		http.Error(w, "The task changed since the board was loaded. Reload the board and try again.", http.StatusConflict)
	} else if errors.Is(err, content.ErrInvalidItem) {
		http.Error(w, "Invalid status", http.StatusBadRequest)
	} else if errors.Is(err, content.ErrItemNotFound) {
		http.NotFound(w, r)
	} else if err != nil {
		s.internalError(w, "move task status", err)
	} else {
		http.Redirect(w, r, "/?view=board", http.StatusSeeOther)
	}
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
