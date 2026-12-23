package content

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

var (
	ErrTimerRunning  = errors.New("you already have a running timer in this project")
	ErrTimeForbidden = errors.New("only the timer's author can stop it")
)

type TimeEntry struct {
	ID       string `yaml:"id" json:"id"`
	Author   string `yaml:"author" json:"author"`
	Created  string `yaml:"created" json:"created"`
	Started  string `yaml:"started" json:"started"`
	Finished string `yaml:"finished,omitempty" json:"finished,omitempty"`
	Source   string `yaml:"source" json:"source"`
	Notes    string `yaml:"notes,omitempty" json:"notes,omitempty"`
	Revision string `yaml:"-" json:"-"`
}

func validateTimeEntry(entry TimeEntry) error {
	if !identifierPattern.MatchString(entry.ID) || !identifierPattern.MatchString(entry.Author) {
		return fmt.Errorf("invalid time entry or author identifier")
	}
	if _, err := time.Parse(time.RFC3339Nano, entry.Created); err != nil {
		return fmt.Errorf("time entry created must be an RFC 3339 timestamp")
	}
	start, err := time.Parse(time.RFC3339Nano, entry.Started)
	if err != nil {
		return fmt.Errorf("time entry started must be an RFC 3339 timestamp")
	}
	if entry.Source != "manual" && entry.Source != "timer" {
		return fmt.Errorf("time entry source must be manual or timer")
	}
	if entry.Source == "manual" && entry.Finished == "" {
		return fmt.Errorf("manual time entries must have a finish timestamp")
	}
	if entry.Finished != "" {
		finish, err := time.Parse(time.RFC3339Nano, entry.Finished)
		if err != nil || !finish.After(start) {
			return fmt.Errorf("time entry finish must be a timestamp later than its start")
		}
	}
	if !utf8.ValidString(entry.Notes) || len(entry.Notes) > 1000 {
		return fmt.Errorf("time entry notes must be UTF-8 and at most 1000 bytes")
	}
	return nil
}

func readTimeEntries(path string, seen map[string]string) ([]TimeEntry, error) {
	directories, err := os.ReadDir(path)
	if err != nil {
		return nil, fmt.Errorf("read time collection: %w", err)
	}
	var result []TimeEntry
	for _, directory := range directories {
		location := filepath.Join(path, directory.Name())
		if !directory.IsDir() {
			return nil, fmt.Errorf("%s: expected a time entry directory", location)
		}
		files, err := os.ReadDir(location)
		if err != nil {
			return nil, fmt.Errorf("read time entry directory: %w", err)
		}
		for _, file := range files {
			if isWriteStage(file.Name()) {
				return nil, interruptedWriteError(filepath.Join(location, file.Name()))
			}
		}
		if len(files) != 1 || files[0].Name() != "entry.yaml" {
			return nil, fmt.Errorf("%s: expected only entry.yaml", location)
		}
		data, err := readDocument(filepath.Join(location, "entry.yaml"))
		if err != nil {
			return nil, err
		}
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		var entry TimeEntry
		if err := decoder.Decode(&entry); err != nil {
			return nil, fmt.Errorf("%s: invalid time entry: %w", location, err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, fmt.Errorf("%s: time entry must contain one YAML document", location)
		}
		if err := validateTimeEntry(entry); err != nil {
			return nil, fmt.Errorf("%s: %w", location, err)
		}
		if entry.ID != directory.Name() {
			return nil, fmt.Errorf("%s: time entry ID must match its directory", location)
		}
		if previous, ok := seen[entry.ID]; ok {
			return nil, fmt.Errorf("%s: duplicate time entry ID (already used in %s)", location, previous)
		}
		seen[entry.ID] = location
		entry.Revision = revision(data)
		result = append(result, entry)
	}
	return result, nil
}

func validateActiveTimers(project Document) error {
	active := make(map[string]bool)
	var visit func(Document) error
	visit = func(item Document) error {
		for _, entry := range item.TimeEntries {
			if entry.Finished == "" {
				if active[entry.Author] {
					return fmt.Errorf("multiple running timers for author %q", entry.Author)
				}
				active[entry.Author] = true
			}
		}
		for _, child := range item.Children {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(project)
}

// ActiveTimer finds the author's single active timer and its owner.
func ActiveTimer(project Document, author string) (Document, TimeEntry, bool) {
	for _, entry := range project.TimeEntries {
		if entry.Author == author && entry.Finished == "" {
			return project, entry, true
		}
	}
	for _, child := range project.Children {
		if owner, entry, found := ActiveTimer(child, author); found {
			return owner, entry, true
		}
	}
	return Document{}, TimeEntry{}, false
}

// StartTimer and AddTime create owner-local records. Callers serialize all writes.
func StartTimer(root, ownerID, author, notes string, now time.Time) (string, error) {
	project, err := LoadProject(root)
	if err != nil {
		return "", err
	}
	if _, _, found := ActiveTimer(project, author); found {
		return "", ErrTimerRunning
	}
	return addTimeEntry(root, project, ownerID, TimeEntry{
		Author: author, Created: now.UTC().Format(time.RFC3339Nano),
		Started: now.UTC().Format(time.RFC3339Nano), Source: "timer", Notes: notes,
	})
}

func AddTime(root, ownerID, author, notes string, start, finish, now time.Time) (string, error) {
	if start.After(now) || finish.After(now) {
		return "", fmt.Errorf("%w: tracked time cannot be in the future", ErrInvalidItem)
	}
	project, err := LoadProject(root)
	if err != nil {
		return "", err
	}
	return addTimeEntry(root, project, ownerID, TimeEntry{
		Author: author, Created: now.UTC().Format(time.RFC3339Nano),
		Started: start.UTC().Format(time.RFC3339Nano), Finished: finish.UTC().Format(time.RFC3339Nano),
		Source: "manual", Notes: notes,
	})
}

func addTimeEntry(root string, project Document, ownerID string, entry TimeEntry) (string, error) {
	owner := findByID(&project, ownerID)
	if owner == nil || owner.Type == "comment" || owner.Type == "attachment" {
		return "", ErrItemNotFound
	}
	id, err := newID("time")
	if err != nil {
		return "", err
	}
	entry.ID = id
	if timeIDUsed(project, id) {
		return "", fmt.Errorf("time entry ID already exists")
	}
	if err := validateTimeEntry(entry); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidItem, err)
	}
	data, err := encodeTimeEntry(entry)
	if err != nil {
		return "", fmt.Errorf("encode time entry: %w", err)
	}
	directory, err := openItemRoot(root, owner.Directory)
	if err != nil {
		return "", err
	}
	defer directory.Close()
	if err := stageAndPublish(directory, "time", id, "time", func(stage string) error {
		return writeNewFile(directory, filepath.Join(stage, "entry.yaml"), data)
	}); err != nil {
		return "", err
	}
	return id, nil
}

func StopTimer(root, ownerID, entryID, author, expected string, now time.Time) error {
	project, err := LoadProject(root)
	if err != nil {
		return err
	}
	owner := findByID(&project, ownerID)
	if owner == nil {
		return ErrItemNotFound
	}
	for _, entry := range owner.TimeEntries {
		if entry.ID != entryID {
			continue
		}
		if entry.Author != author {
			return ErrTimeForbidden
		}
		if entry.Finished != "" || expected == "" || expected != entry.Revision {
			return ErrConflict
		}
		entry.Finished = now.UTC().Format(time.RFC3339Nano)
		if err := validateTimeEntry(entry); err != nil {
			return fmt.Errorf("%w: %v; check the server clock", ErrInvalidItem, err)
		}
		updated, err := encodeTimeEntry(entry)
		if err != nil {
			return fmt.Errorf("encode stopped timer: %w", err)
		}
		directory, err := openItemRoot(root, filepath.Join(owner.Directory, "time", entry.ID))
		if err != nil {
			return err
		}
		defer directory.Close()
		return replaceDocument(directory, "entry.yaml", expected, updated)
	}
	return ErrItemNotFound
}

func encodeTimeEntry(entry TimeEntry) ([]byte, error) {
	var node yaml.Node
	if err := node.Encode(entry); err != nil {
		return nil, err
	}
	if node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("time entry metadata is not a mapping")
	}
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == "notes" {
			// Node.Encode can normalize multiline strings; restore and quote the original.
			node.Content[i+1].Value, node.Content[i+1].Style = entry.Notes, yaml.DoubleQuotedStyle
			break
		}
	}
	data, err := yaml.Marshal(&node)
	if err != nil {
		return nil, err
	}
	var decoded TimeEntry
	if err := yaml.Unmarshal(data, &decoded); err != nil {
		return nil, fmt.Errorf("verify encoded time entry: %w", err)
	}
	entry.Revision = ""
	if decoded != entry {
		return nil, fmt.Errorf("time entry cannot be encoded without altering data")
	}
	return data, nil
}

func openItemRoot(projectRoot, path string) (*os.Root, error) {
	relative, err := filepath.Rel(projectRoot, path)
	if err != nil || !filepath.IsLocal(relative) {
		return nil, fmt.Errorf("invalid item location")
	}
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("open project: %w", err)
	}
	defer root.Close()
	directory, err := root.OpenRoot(relative)
	if err != nil {
		return nil, fmt.Errorf("open item: %w", err)
	}
	return directory, nil
}

func timeIDUsed(project Document, id string) bool {
	if project.ID == id {
		return true
	}
	for _, entry := range project.TimeEntries {
		if entry.ID == id {
			return true
		}
	}
	for _, child := range project.Children {
		if timeIDUsed(child, id) {
			return true
		}
	}
	return false
}
