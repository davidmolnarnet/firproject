package content

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/davidmolnarnet/firproject/internal/fsutil"
	"gopkg.in/yaml.v3"
)

const (
	MaxTitleRunes       = 200
	MaxDescriptionBytes = 64 << 10
)

var ErrInvalidItem = errors.New("invalid item")

// NewItem contains the editable fields for a new project item.
type NewItem struct {
	Type           string
	Title          string
	Description    string
	Start          string
	Due            string
	End            string
	Status         string
	StatusProvided bool
	Priority       string
	Severity       string
	PlannedStart   string
	PlannedFinish  string
}

// AllowedChildren lists item types that can be created under a parent.
func AllowedChildren(parentType string) []string {
	order := []string{"epic", "feature", "task", "milestone", "event"}
	spec, ok := kinds[parentType]
	if !ok {
		return nil
	}
	var result []string
	for _, kind := range order {
		for _, child := range spec.children {
			if child == kind {
				result = append(result, kind)
				break
			}
		}
	}
	return result
}

func validateNewText(title, description string) error {
	if !utf8.ValidString(title) || strings.TrimSpace(title) == "" || utf8.RuneCountInString(title) > MaxTitleRunes {
		return fmt.Errorf("%w: title is required and must be at most %d characters", ErrInvalidItem, MaxTitleRunes)
	}
	if !utf8.ValidString(description) || len(description) > MaxDescriptionBytes {
		return fmt.Errorf("%w: description must be UTF-8 and at most %d bytes", ErrInvalidItem, MaxDescriptionBytes)
	}
	return nil
}

func encodeDocument(meta Metadata, description string) ([]byte, error) {
	header, err := yaml.Marshal(struct {
		Type          string `yaml:"type"`
		ID            string `yaml:"id"`
		Title         string `yaml:"title"`
		Status        string `yaml:"status,omitempty"`
		Priority      string `yaml:"priority,omitempty"`
		Severity      string `yaml:"severity,omitempty"`
		PlannedStart  string `yaml:"planned_start,omitempty"`
		PlannedFinish string `yaml:"planned_finish,omitempty"`
		Start         string `yaml:"start,omitempty"`
		Due           string `yaml:"due,omitempty"`
		End           string `yaml:"end,omitempty"`
		Author        string `yaml:"author,omitempty"`
		Created       string `yaml:"created,omitempty"`
	}{meta.Type, meta.ID, meta.Title, meta.Status, meta.Priority, meta.Severity, meta.PlannedStart, meta.PlannedFinish, meta.Start, meta.Due, meta.End, meta.Author, meta.Created})
	if err != nil {
		return nil, fmt.Errorf("encode metadata: %w", err)
	}
	document := append([]byte("---\n"), header...)
	document = append(document, []byte("---\n")...)
	if description != "" {
		document = append(document, '\n')
		document = append(document, description...)
		if !strings.HasSuffix(description, "\n") {
			document = append(document, '\n')
		}
	}
	if len(document) > maxDocumentSize {
		return nil, fmt.Errorf("%w: document is too large", ErrInvalidItem)
	}
	return document, nil
}

// InitProject creates a project in a new directory without replacing files.
func InitProject(path, id, title string) (err error) {
	return initProjectWithSync(path, id, title, fsutil.SyncDirectory)
}

func initProjectWithSync(path, id, title string, syncDir func(*os.Root, string) error) (err error) {
	if !identifierPattern.MatchString(id) {
		return fmt.Errorf("%w: project id must start with a lowercase letter or digit and contain at most 64 lowercase letters, digits or hyphens", ErrInvalidItem)
	}
	if err := validateNewText(title, ""); err != nil {
		return err
	}
	document, err := encodeDocument(Metadata{Type: "project", ID: id, Title: strings.TrimSpace(title), Status: "open"}, "")
	if err != nil {
		return err
	}
	parentPath, _ := filepath.Split(projectPathWithoutTrailingDots(path))
	if parentPath == "" {
		parentPath = "."
	}
	parent, err := os.OpenRoot(parentPath)
	if err != nil {
		return fmt.Errorf("open project parent directory: %w", err)
	}
	defer func() {
		if closeErr := parent.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("%w: close project parent directory: %w", ErrWriteRecoveryRequired, closeErr))
		}
	}()
	parentInfo, err := parent.Stat(".")
	if err != nil {
		return fmt.Errorf("inspect project parent directory: %w", err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		return fmt.Errorf("create project directory: %w", err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("%w: inspect created project directory: %w", ErrWriteRecoveryRequired, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: created project directory was replaced", ErrWriteRecoveryRequired)
	}
	documentWritten := false
	defer func() {
		if err != nil && !documentWritten {
			if cleanupErr := cleanupFailedProjectDirectory(path, info, parent, syncDir); cleanupErr != nil {
				err = errors.Join(err, cleanupErr)
			}
		}
	}()
	root, err := os.OpenRoot(path)
	if err != nil {
		return fmt.Errorf("open new project: %w", err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("%w: close new project directory: %w", ErrWriteRecoveryRequired, closeErr))
		}
	}()
	opened, err := root.Stat(".")
	if err != nil {
		return fmt.Errorf("inspect opened project directory: %w", err)
	}
	if !os.SameFile(info, opened) {
		return fmt.Errorf("opened project directory was replaced; inspect it before recovery")
	}
	if err := verifyOwnedProjectDirectory(path, info); err != nil {
		return err
	}
	currentParent, err := os.Stat(parentPath)
	if err != nil {
		return fmt.Errorf("inspect project parent directory: %w", err)
	}
	if !os.SameFile(parentInfo, currentParent) {
		return fmt.Errorf("project parent directory was replaced; inspect it before recovery")
	}
	if err := writeNewFile(root, "project.md", document); err != nil {
		return fmt.Errorf("write project: %w", err)
	}
	documentWritten = true
	projectErr := syncDir(root, ".")
	parentErr := syncDir(parent, ".")
	if err := errors.Join(projectErr, parentErr); err != nil {
		return fmt.Errorf("%w: project was created but directory sync failed: %w", ErrWriteRecoveryRequired, err)
	}
	return nil
}

func verifyOwnedProjectDirectory(path string, expected os.FileInfo) error {
	current, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect project directory: %w", err)
	}
	if !current.IsDir() || !os.SameFile(current, expected) {
		return fmt.Errorf("project directory was replaced; inspect it before recovery")
	}
	return nil
}

func removeOwnedProjectDirectory(path string, expected os.FileInfo) error {
	if err := verifyOwnedProjectDirectory(path, expected); err != nil {
		return err
	}
	return os.Remove(path)
}

func cleanupFailedProjectDirectory(path string, expected os.FileInfo, parent *os.Root, syncDir func(*os.Root, string) error) error {
	if err := removeOwnedProjectDirectory(path, expected); err != nil {
		return fmt.Errorf("%w: inspect the remaining project directory: %w", ErrWriteRecoveryRequired, err)
	}
	if err := syncDir(parent, "."); err != nil {
		return fmt.Errorf("%w: project directory was removed but cleanup sync failed: %w", ErrWriteRecoveryRequired, err)
	}
	return nil
}

// CreateItem appends a new item without modifying an existing document.
// Callers must serialize project reads and writes while this runs.
func CreateItem(projectRoot, parentID string, input NewItem) (string, error) {
	if err := validateNewText(input.Title, input.Description); err != nil {
		return "", err
	}
	project, err := LoadProject(projectRoot)
	if err != nil {
		return "", err
	}
	parent := findByID(&project, parentID)
	if parent == nil || parent.Type == "comment" || parent.Type == "attachment" {
		return "", ErrItemNotFound
	}
	collection := ""
	for name, childType := range kinds[parent.Type].children {
		if childType == input.Type && childType != "comment" && childType != "attachment" {
			collection = name
			break
		}
	}
	if collection == "" {
		return "", fmt.Errorf("%w: %s cannot be created under %s", ErrInvalidItem, input.Type, parent.Type)
	}
	id, err := newID(input.Type)
	if err != nil {
		return "", err
	}
	if findByID(&project, id) != nil {
		return "", fmt.Errorf("item id already exists")
	}
	meta := Metadata{Type: input.Type, ID: id, Title: strings.TrimSpace(input.Title), Start: input.Start, Due: input.Due, End: input.End,
		Status: input.Status, Priority: input.Priority, Severity: input.Severity, PlannedStart: input.PlannedStart, PlannedFinish: input.PlannedFinish}
	if meta.Status == "" && !input.StatusProvided {
		meta.Status = "open"
	}
	if !validStatus(meta.Status) {
		return "", fmt.Errorf("%w: invalid status", ErrInvalidItem)
	}
	if err := validateFields(meta); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidItem, err)
	}
	document, err := encodeDocument(meta, input.Description)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(projectRoot, parent.Directory)
	if err != nil || !filepath.IsLocal(relative) {
		return "", fmt.Errorf("invalid parent location")
	}
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return "", fmt.Errorf("open project: %w", err)
	}
	defer root.Close()
	parentRoot, err := root.OpenRoot(relative)
	if err != nil {
		return "", fmt.Errorf("open parent: %w", err)
	}
	defer parentRoot.Close()
	err = stageAndPublish(parentRoot, collection, id, "create", func(stage string) error {
		if err := writeNewFile(parentRoot, filepath.Join(stage, kinds[input.Type].document), document); err != nil {
			return fmt.Errorf("write item: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}
