package content

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const maxDocumentSize = 1 << 20

var identifierPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Metadata describes an object in a project.
type Metadata struct {
	Type          string   `yaml:"type" json:"type"`
	ID            string   `yaml:"id" json:"id"`
	Title         string   `yaml:"title" json:"title"`
	Status        string   `yaml:"status" json:"status,omitempty"`
	Priority      string   `yaml:"priority" json:"priority,omitempty"`
	Severity      string   `yaml:"severity" json:"severity,omitempty"`
	PlannedStart  string   `yaml:"planned_start" json:"planned_start,omitempty"`
	PlannedFinish string   `yaml:"planned_finish" json:"planned_finish,omitempty"`
	Assignees     []string `yaml:"assignees" json:"assignees,omitempty"`
	Start         string   `yaml:"start" json:"start,omitempty"`
	Due           string   `yaml:"due" json:"due,omitempty"`
	End           string   `yaml:"end" json:"end,omitempty"`
	Author        string   `yaml:"author" json:"author,omitempty"`
	Created       string   `yaml:"created" json:"created,omitempty"`
}

// Document is a validated project object and its direct children.
type Document struct {
	Metadata
	Description string      `json:"description"`
	Children    []Document  `json:"children,omitempty"`
	Directory   string      `json:"-"`
	Revision    string      `json:"-"`
	TimeEntries []TimeEntry `json:"time_entries,omitempty"`
}

type objectKind struct {
	document string
	children map[string]string
}

var kinds = map[string]objectKind{
	"project":    {document: "project.md", children: map[string]string{"epics": "epic", "features": "feature", "tasks": "task", "milestones": "milestone", "events": "event", "comments": "comment", "attachments": "attachment"}},
	"epic":       {document: "epic.md", children: map[string]string{"features": "feature", "tasks": "task", "comments": "comment", "attachments": "attachment"}},
	"feature":    {document: "feature.md", children: map[string]string{"tasks": "task", "comments": "comment", "attachments": "attachment"}},
	"task":       {document: "task.md", children: map[string]string{"tasks": "task", "comments": "comment", "attachments": "attachment"}},
	"milestone":  {document: "milestone.md", children: map[string]string{"comments": "comment", "attachments": "attachment"}},
	"event":      {document: "event.md", children: map[string]string{"comments": "comment", "attachments": "attachment"}},
	"comment":    {document: "comment.md"},
	"attachment": {document: "attachment.md"},
}

// ValidateProject checks the supported content layout without modifying files.
func ValidateProject(root string) error {
	_, err := LoadProject(root)
	return err
}

// LoadProject reads and validates the entire project without modifying files.
func LoadProject(root string) (Document, error) {
	root, err := normalizeProjectPath(root)
	if err != nil {
		return Document{}, err
	}
	project, err := validateObject(root, "project", false, make(map[string]string))
	if err != nil {
		return Document{}, err
	}
	if err := validateActiveTimers(project); err != nil {
		return Document{}, err
	}
	return project, nil
}

func validateObject(path, kind string, checkDirectoryID bool, seen map[string]string) (Document, error) {
	spec := kinds[kind]
	data, err := readDocument(filepath.Join(path, spec.document))
	if err != nil {
		return Document{}, err
	}
	meta, description, err := parseDocument(data)
	if err != nil {
		return Document{}, fmt.Errorf("%s: %w", filepath.Join(path, spec.document), err)
	}
	if meta.Type != kind {
		return Document{}, fmt.Errorf("%s: expected type %q, got %q", path, kind, meta.Type)
	}
	if !identifierPattern.MatchString(meta.ID) {
		return Document{}, fmt.Errorf("%s: invalid id %q", path, meta.ID)
	}
	if checkDirectoryID && filepath.Base(path) != meta.ID {
		return Document{}, fmt.Errorf("%s: directory name must match id %q", path, meta.ID)
	}
	if kind != "comment" && strings.TrimSpace(meta.Title) == "" {
		return Document{}, fmt.Errorf("%s: title must not be empty", path)
	}
	if kind == "comment" && strings.TrimSpace(description) == "" {
		return Document{}, fmt.Errorf("%s: comment must not be empty", path)
	}
	if kind == "attachment" {
		if err := validateAttachment(path, meta.Title); err != nil {
			return Document{}, err
		}
	}
	for _, id := range meta.Assignees {
		if !identifierPattern.MatchString(id) {
			return Document{}, fmt.Errorf("%s: invalid assignee id %q", path, id)
		}
	}
	if err := validateFields(meta); err != nil {
		return Document{}, fmt.Errorf("%s: %w", path, err)
	}
	if previous, ok := seen[meta.ID]; ok {
		return Document{}, fmt.Errorf("%s: duplicate id %q (already used in %s)", path, meta.ID, previous)
	}
	seen[meta.ID] = path

	document := Document{Metadata: meta, Description: description, Directory: path, Revision: revision(data)}
	entries, err := os.ReadDir(path)
	if err != nil {
		return Document{}, fmt.Errorf("%s: %w", path, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == spec.document || (kind == "attachment" && name == "data") {
			continue
		}
		if isWriteStage(name) {
			return Document{}, interruptedWriteError(filepath.Join(path, name))
		}
		if name == "lists" && entry.IsDir() && (kind == "project" || kind == "epic" || kind == "feature") {
			return Document{}, fmt.Errorf("%s: legacy Task List content is no longer supported; preserve the project and see the preview reset instructions", filepath.Join(path, name))
		}
		if kind == "project" && name == ProjectLockName {
			if !entry.IsDir() {
				return Document{}, fmt.Errorf("%s: server lock must be an empty directory", filepath.Join(path, name))
			}

			contents, err := os.ReadDir(filepath.Join(path, name))
			if err != nil {
				return Document{}, fmt.Errorf("inspect server lock: %w", err)
			}
			if len(contents) != 0 {
				return Document{}, fmt.Errorf("%s: server lock must be an empty directory", filepath.Join(path, name))
			}
			continue
		}
		if name == "time" && kind != "comment" && kind != "attachment" && entry.IsDir() {
			document.TimeEntries, err = readTimeEntries(filepath.Join(path, name), seen)
			if err != nil {
				return Document{}, err
			}
			continue
		}
		childKind, ok := spec.children[name]
		if !ok || !entry.IsDir() {
			return Document{}, fmt.Errorf("%s: unexpected file or directory", filepath.Join(path, name))
		}
		children, err := validateCollection(filepath.Join(path, name), childKind, seen)
		if err != nil {
			return Document{}, err
		}
		document.Children = append(document.Children, children...)
	}
	return document, nil
}

func isWriteStage(name string) bool {
	for _, prefix := range []string{".fir-create-", ".fir-comment-", ".fir-upload-", ".fir-time-", ".fir-edit-"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func interruptedWriteError(path string) error {
	return fmt.Errorf("%w: %s: possible interrupted write; stop the preview and inspect and preserve the staged data before recovery", ErrWriteRecoveryRequired, path)
}

func validateCollection(path, kind string, seen map[string]string) ([]Document, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var children []Document
	for _, entry := range entries {
		child := filepath.Join(path, entry.Name())
		if !entry.IsDir() {
			return nil, fmt.Errorf("%s: expected an object directory", child)
		}
		document, err := validateObject(child, kind, true, seen)
		if err != nil {
			return nil, err
		}
		children = append(children, document)
	}
	return children, nil
}

func readDocument(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: expected a regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	data, err := readAndCloseDocument(file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return data, nil
}

func readAndCloseDocument(file io.ReadCloser) ([]byte, error) {
	data, readErr := io.ReadAll(io.LimitReader(file, maxDocumentSize+1))
	if readErr == nil && len(data) > maxDocumentSize {
		readErr = fmt.Errorf("document exceeds %d bytes", maxDocumentSize)
	}
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, err
	}
	return data, nil
}

func parseDocument(data []byte) (Metadata, string, error) {
	var meta Metadata
	header, body, err := splitDocument(data)
	if err != nil {
		return meta, "", err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(header))
	decoder.KnownFields(true)
	if err := decoder.Decode(&meta); err != nil {
		return meta, "", fmt.Errorf("invalid metadata: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return meta, "", fmt.Errorf("invalid metadata: %w", err)
		}
		return meta, "", fmt.Errorf("metadata must contain only one YAML document")
	}
	return meta, string(body), nil
}

func splitDocument(data []byte) ([]byte, []byte, error) {
	if !utf8.Valid(data) {
		return nil, nil, fmt.Errorf("document must be valid UTF-8")
	}
	firstEnd := bytes.IndexByte(data, '\n')
	if firstEnd < 0 || !bytes.Equal(bytes.TrimSuffix(data[:firstEnd], []byte("\r")), []byte("---")) {
		return nil, nil, fmt.Errorf("missing YAML front matter")
	}
	headerStart := firstEnd + 1
	closingStart, bodyStart := -1, -1
	for pos := headerStart; pos < len(data); {
		lineEnd := bytes.IndexByte(data[pos:], '\n')
		next := len(data)
		if lineEnd >= 0 {
			lineEnd += pos
			next = lineEnd + 1
		} else {
			lineEnd = len(data)
		}
		if bytes.Equal(bytes.TrimSuffix(data[pos:lineEnd], []byte("\r")), []byte("---")) {
			closingStart, bodyStart = pos, next
			break
		}
		pos = next
	}
	if closingStart < 0 {
		return nil, nil, fmt.Errorf("missing closing front matter delimiter")
	}
	return data[headerStart:closingStart], data[bodyStart:], nil
}

func validateFields(meta Metadata) error {
	if meta.Type != "comment" && (meta.Author != "" || meta.Created != "") {
		return fmt.Errorf("author and created are only supported on comments")
	}
	if meta.Type == "comment" {
		if !identifierPattern.MatchString(meta.Author) {
			return fmt.Errorf("invalid comment author id %q", meta.Author)
		}
		if _, err := time.Parse(time.RFC3339, meta.Created); err != nil {
			return fmt.Errorf("comment created must be an RFC 3339 timestamp")
		}
	}
	if meta.Type == "comment" || meta.Type == "attachment" {
		if meta.Priority != "" || meta.Severity != "" || meta.PlannedStart != "" || meta.PlannedFinish != "" {
			return fmt.Errorf("planning fields are only supported on project items")
		}
	} else {
		if err := validateDate("planned_start", meta.PlannedStart, false); err != nil {
			return err
		}
		if err := validateDate("planned_finish", meta.PlannedFinish, false); err != nil {
			return err
		}
		if meta.PlannedStart != "" && meta.PlannedFinish != "" && meta.PlannedFinish < meta.PlannedStart {
			return fmt.Errorf("planned finish date must not precede planned start date")
		}
		if !validPriority(meta.Priority) || !validSeverity(meta.Severity) {
			return fmt.Errorf("invalid priority or severity")
		}
	}
	switch meta.Type {
	case "task":
		if meta.End != "" {
			return fmt.Errorf("end is only supported on events")
		}
		if err := validateDate("start", meta.Start, false); err != nil {
			return err
		}
		if err := validateDate("due", meta.Due, false); err != nil {
			return err
		}
		if meta.Start != "" && meta.Due != "" && meta.Due < meta.Start {
			return fmt.Errorf("due date must not precede start date")
		}
	case "milestone":
		if meta.Start != "" || meta.End != "" {
			return fmt.Errorf("milestones only support a due date")
		}
		if err := validateDate("due", meta.Due, true); err != nil {
			return err
		}
	case "event":
		if meta.Due != "" {
			return fmt.Errorf("events do not support a due date")
		}
		start, err := time.Parse(time.RFC3339, meta.Start)
		if err != nil {
			return fmt.Errorf("event start must be an RFC 3339 timestamp")
		}
		end, err := time.Parse(time.RFC3339, meta.End)
		if err != nil {
			return fmt.Errorf("event end must be an RFC 3339 timestamp")
		}
		if !end.After(start) {
			return fmt.Errorf("event end must be after start")
		}
	default:
		if meta.Start != "" || meta.Due != "" || meta.End != "" {
			return fmt.Errorf("dates are only supported on tasks, milestones and events")
		}
	}
	return nil
}

func validateDate(name, value string, required bool) error {
	if value == "" && !required {
		return nil
	}
	if _, err := time.Parse("2006-01-02", value); err != nil {
		return fmt.Errorf("%s must be a valid YYYY-MM-DD date", name)
	}
	return nil
}
