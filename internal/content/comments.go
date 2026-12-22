package content

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// AddComment appends a comment beneath its owner without changing existing files.
// Callers must serialize project reads and writes while this runs.
func AddComment(projectRoot, ownerID, author, body string) (string, error) {
	if !identifierPattern.MatchString(author) {
		return "", fmt.Errorf("%w: invalid comment author identifier", ErrInvalidItem)
	}
	if !utf8.ValidString(body) || strings.TrimSpace(body) == "" || len(body) > MaxDescriptionBytes {
		return "", fmt.Errorf("%w: comment must be non-empty UTF-8 text of at most %d bytes", ErrInvalidItem, MaxDescriptionBytes)
	}
	project, err := LoadProject(projectRoot)
	if err != nil {
		return "", err
	}
	owner := findByID(&project, ownerID)
	if owner == nil || kinds[owner.Type].children["comments"] != "comment" {
		return "", ErrItemNotFound
	}
	id, err := newID("comment")
	if err != nil {
		return "", err
	}
	if findByID(&project, id) != nil {
		return "", fmt.Errorf("comment id already exists")
	}
	meta := Metadata{Type: "comment", ID: id, Author: author, Created: time.Now().UTC().Format(time.RFC3339)}
	if err := validateFields(meta); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidItem, err)
	}
	document, err := encodeDocument(meta, body)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(projectRoot, owner.Directory)
	if err != nil || !filepath.IsLocal(relative) {
		return "", fmt.Errorf("invalid comment owner location")
	}
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return "", fmt.Errorf("open project: %w", err)
	}
	defer root.Close()
	itemRoot, err := root.OpenRoot(relative)
	if err != nil {
		return "", fmt.Errorf("open comment owner: %w", err)
	}
	defer itemRoot.Close()
	if err := stageAndPublish(itemRoot, "comments", id, "comment", func(stage string) error {
		if err := writeNewFile(itemRoot, filepath.Join(stage, "comment.md"), document); err != nil {
			return fmt.Errorf("write comment: %w", err)
		}
		return nil
	}); err != nil {
		return "", err
	}
	return id, nil
}
