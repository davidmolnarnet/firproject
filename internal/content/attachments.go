package content

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const MaxAttachmentSize int64 = 10 << 20

var (
	ErrAttachmentTooLarge = errors.New("attachment exceeds 10 MiB")
	ErrInvalidFilename    = errors.New("invalid attachment filename")
	ErrItemNotFound       = errors.New("item not found")
)

func validateFilename(name string) error {
	if !utf8.ValidString(name) || len(name) == 0 || len(name) > 255 ||
		strings.TrimSpace(name) != name || name == "." || name == ".." ||
		strings.ContainsAny(name, `/\`) {
		return ErrInvalidFilename
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return ErrInvalidFilename
		}
	}
	return nil
}

func validateAttachment(path, filename string) error {
	if err := validateFilename(filename); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	info, err := os.Lstat(filepath.Join(path, "data"))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: attachment data must be a regular file", path)
	}
	if info.Size() > MaxAttachmentSize {
		return fmt.Errorf("%s: %w", path, ErrAttachmentTooLarge)
	}
	return nil
}

func findByID(doc *Document, id string) *Document {
	if doc.ID == id {
		return doc
	}
	for i := range doc.Children {
		if found := findByID(&doc.Children[i], id); found != nil {
			return found
		}
	}
	return nil
}

// AddAttachment stores one file beneath its owning object. Callers must
// serialize project reads and writes while this operation is in progress.
func AddAttachment(projectRoot, ownerID, filename string, source io.Reader) (id string, err error) {
	if err := validateFilename(filename); err != nil {
		return "", err
	}
	project, err := LoadProject(projectRoot)
	if err != nil {
		return "", err
	}
	owner := findByID(&project, ownerID)
	if owner == nil || owner.Type == "comment" || owner.Type == "attachment" {
		return "", ErrItemNotFound
	}
	id, err = newID("att")
	if err != nil {
		return "", err
	}
	if findByID(&project, id) != nil {
		return "", fmt.Errorf("attachment id already exists")
	}
	relative, err := filepath.Rel(projectRoot, owner.Directory)
	if err != nil || !filepath.IsLocal(relative) {
		return "", fmt.Errorf("invalid item location")
	}
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return "", fmt.Errorf("open project: %w", err)
	}
	defer root.Close()
	itemRoot, err := root.OpenRoot(relative)
	if err != nil {
		return "", fmt.Errorf("open item: %w", err)
	}
	defer itemRoot.Close()
	meta, err := yaml.Marshal(struct {
		Type  string `yaml:"type"`
		ID    string `yaml:"id"`
		Title string `yaml:"title"`
	}{Type: "attachment", ID: id, Title: filename})
	if err != nil {
		return "", fmt.Errorf("encode attachment metadata: %w", err)
	}
	document := append([]byte("---\n"), meta...)
	document = append(document, []byte("---\n")...)
	err = stageAndPublish(itemRoot, "attachments", id, "upload", func(stage string) error {
		data, err := itemRoot.OpenFile(filepath.Join(stage, "data"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return fmt.Errorf("create attachment data: %w", err)
		}
		written, copyErr := io.Copy(data, io.LimitReader(source, MaxAttachmentSize+1))
		closeErr := data.Close()
		if copyErr != nil || closeErr != nil {
			return fmt.Errorf("write attachment: %w", errors.Join(copyErr, closeErr))
		}
		if written > MaxAttachmentSize {
			return ErrAttachmentTooLarge
		}
		if err := writeNewFile(itemRoot, filepath.Join(stage, "attachment.md"), document); err != nil {
			return fmt.Errorf("write attachment metadata: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// OpenAttachment opens a validated attachment within its project root.
func OpenAttachment(projectRoot, id string) (*os.File, string, int64, error) {
	project, err := LoadProject(projectRoot)
	if err != nil {
		return nil, "", 0, err
	}
	attachment := findByID(&project, id)
	if attachment == nil || attachment.Type != "attachment" {
		return nil, "", 0, ErrItemNotFound
	}
	relative, err := filepath.Rel(projectRoot, attachment.Directory)
	if err != nil || !filepath.IsLocal(relative) {
		return nil, "", 0, fmt.Errorf("invalid attachment location")
	}
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return nil, "", 0, err
	}
	defer root.Close()
	file, err := root.Open(filepath.Join(relative, "data"))
	if err != nil {
		return nil, "", 0, fmt.Errorf("open attachment: %w", err)
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New("not a regular file")
	}
	if err == nil && info.Size() > MaxAttachmentSize {
		err = ErrAttachmentTooLarge
	}
	if err != nil {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
		return nil, "", 0, fmt.Errorf("invalid attachment data: %w", err)
	}
	return file, attachment.Title, info.Size(), nil
}
