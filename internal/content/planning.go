package content

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/davidmolnarnet/firproject/internal/fsutil"
	"gopkg.in/yaml.v3"
)

var ErrConflict = errors.New("item changed since it was opened")

type PlanningFields struct {
	Status        string
	Priority      string
	Severity      string
	PlannedStart  string
	PlannedFinish string
}

func validStatus(value string) bool {
	return value == "" || value == "open" || value == "in-progress" || value == "done"
}

func validPriority(value string) bool {
	return value == "" || value == "low" || value == "medium" || value == "high" || value == "urgent"
}

func validSeverity(value string) bool {
	return value == "" || value == "minor" || value == "moderate" || value == "major" || value == "critical"
}

func revision(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ReadPlanning returns a work item and a revision for optimistic concurrency.
// Callers must serialize project reads and writes with other preview operations.
func ReadPlanning(projectRoot, id string) (Document, string, error) {
	project, err := LoadProject(projectRoot)
	if err != nil {
		return Document{}, "", err
	}
	item := findByID(&project, id)
	if item == nil || item.Type == "comment" || item.Type == "attachment" {
		return Document{}, "", ErrItemNotFound
	}
	data, err := readDocument(filepath.Join(item.Directory, kinds[item.Type].document))
	if err != nil {
		return Document{}, "", err
	}
	meta, body, err := parseDocument(data)
	if err != nil {
		return Document{}, "", err
	}
	if !reflect.DeepEqual(meta, item.Metadata) || body != item.Description {
		return Document{}, "", ErrConflict
	}
	return *item, revision(data), nil
}

// UpdatePlanning changes only the planning fields, rejecting stale revisions.
// External writers must not modify the project concurrently with this operation.
func UpdatePlanning(projectRoot, id, expected string, fields PlanningFields) error {
	item, current, err := ReadPlanning(projectRoot, id)
	if err != nil {
		return err
	}
	if expected == "" || expected != current {
		return ErrConflict
	}
	if !validStatus(fields.Status) && fields.Status != item.Status {
		return fmt.Errorf("%w: invalid status", ErrInvalidItem)
	}
	meta := item.Metadata
	meta.Status, meta.Priority, meta.Severity = fields.Status, fields.Priority, fields.Severity
	meta.PlannedStart, meta.PlannedFinish = fields.PlannedStart, fields.PlannedFinish
	if err := validateFields(meta); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidItem, err)
	}
	return updateDocument(projectRoot, item, expected, meta, item.Description, []documentField{
		{"status", fields.Status}, {"priority", fields.Priority}, {"severity", fields.Severity},
		{"planned_start", fields.PlannedStart}, {"planned_finish", fields.PlannedFinish},
	})
}

// UpdateText changes a work item's title and body, rejecting stale revisions.
// External writers must not modify the project concurrently with this operation.
func UpdateText(projectRoot, id, expected, title, description string) error {
	item, current, err := ReadPlanning(projectRoot, id)
	if err != nil {
		return err
	}
	if expected == "" || expected != current {
		return ErrConflict
	}
	if err := validateNewText(title, description); err != nil {
		return err
	}
	meta := item.Metadata
	meta.Title = strings.TrimSpace(title)
	return updateDocument(projectRoot, item, expected, meta, description, []documentField{{"title", meta.Title}})
}

type documentField struct {
	key, value string
}

func updateDocument(projectRoot string, item Document, expected string, meta Metadata, body string, updates []documentField) (err error) {
	path := filepath.Join(item.Directory, kinds[item.Type].document)
	original, err := readDocument(path)
	if err != nil {
		return err
	}
	if revision(original) != expected {
		return ErrConflict
	}
	header, _, err := splitDocument(original)
	if err != nil {
		return err
	}
	var node yaml.Node
	if err := yaml.Unmarshal(header, &node); err != nil {
		return fmt.Errorf("parse metadata for update: %w", err)
	}
	if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("metadata is not a mapping")
	}
	mapping := node.Content[0]
	for _, update := range updates {
		var value *yaml.Node
		for i := 0; i < len(mapping.Content); i += 2 {
			if mapping.Content[i].Value == update.key {
				value = mapping.Content[i+1]
				break
			}
		}
		if value == nil {
			if update.value == "" {
				continue
			}
			value = &yaml.Node{}
			mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: update.key}, value)
		}
		value.Kind, value.Tag, value.Value, value.Style, value.Alias = yaml.ScalarNode, "!!str", update.value, 0, nil
	}
	var out bytes.Buffer
	out.WriteString("---\n")
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&node); err != nil {
		return fmt.Errorf("encode metadata: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return fmt.Errorf("finish metadata: %w", err)
	}
	out.WriteString("---\n")
	out.WriteString(body)
	updated := out.Bytes()
	if len(updated) > maxDocumentSize {
		return fmt.Errorf("%w: document is too large", ErrInvalidItem)
	}
	check, description, err := parseDocument(updated)
	if err != nil || !reflect.DeepEqual(check, meta) || description != body {
		return fmt.Errorf("metadata cannot be updated without altering other content")
	}
	relative, err := filepath.Rel(projectRoot, item.Directory)
	if err != nil || !filepath.IsLocal(relative) {
		return fmt.Errorf("invalid item location")
	}
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return fmt.Errorf("open project: %w", err)
	}
	defer root.Close()
	dir, err := root.OpenRoot(relative)
	if err != nil {
		return fmt.Errorf("open item: %w", err)
	}
	defer dir.Close()
	filename := kinds[item.Type].document
	return replaceDocument(dir, filename, expected, updated)
}

func replaceDocument(dir *os.Root, filename, expected string, updated []byte) (err error) {
	return replaceDocumentWithSync(dir, filename, expected, updated, fsutil.SyncDirectory)
}

func replaceDocumentWithSync(dir *os.Root, filename, expected string, updated []byte, syncDir func(*os.Root, string) error) (err error) {
	info, err := dir.Lstat(filename)
	if err != nil {
		return fmt.Errorf("inspect item document: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("item document is not a regular file")
	}
	idPart, err := newID("edit")
	if err != nil {
		return err
	}
	stage := ".fir-" + idPart
	file, err := dir.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create staged item: %w", err)
	}
	stageInfo, err := file.Stat()
	if err != nil {
		return errors.Join(fmt.Errorf("%w: inspect staged item: %w", ErrWriteRecoveryRequired, err), file.Close())
	}
	published := false
	defer func() {
		if err != nil && !published {
			if cleanupErr := removeOwnedStage(dir, stage, stageInfo, false); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("%w: remove staged file: %w", ErrWriteRecoveryRequired, cleanupErr))
			} else if syncErr := syncDir(dir, "."); syncErr != nil {
				err = errors.Join(err, fmt.Errorf("%w: staged file was removed but cleanup sync failed: %w", ErrWriteRecoveryRequired, syncErr))
			}
		}
	}()
	if err := syncDir(dir, "."); err != nil {
		return errors.Join(fmt.Errorf("sync staging directory: %w", err), file.Close())
	}
	_, writeErr := file.Write(updated)
	if writeErr == nil {
		if err := file.Chmod(info.Mode().Perm()); err != nil {
			writeErr = fmt.Errorf("preserve document permissions: %w", err)
		}
	}
	if err := finishWrite(file, writeErr); err != nil {
		return fmt.Errorf("write staged item: %w", err)
	}
	original, err := dir.Open(filename)
	if err != nil {
		return fmt.Errorf("reopen original document: %w", err)
	}
	latest, readErr := io.ReadAll(io.LimitReader(original, maxDocumentSize+1))
	closeErr := original.Close()
	if readErr != nil || closeErr != nil {
		return fmt.Errorf("recheck original document: %w", errors.Join(readErr, closeErr))
	}
	if revision(latest) != expected {
		return ErrConflict
	}
	if err := checkStage(dir, stage, stageInfo); err != nil {
		return err
	}
	if err := dir.Rename(stage, filename); err != nil {
		return fmt.Errorf("publish item update: %w", err)
	}
	published = true
	if err := syncDir(dir, "."); err != nil {
		return fmt.Errorf("%w: item update was published but directory sync failed: %w", ErrWriteRecoveryRequired, err)
	}
	return nil
}
