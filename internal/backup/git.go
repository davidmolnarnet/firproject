// Package backup snapshots projects into explicitly initialized backup repositories.
package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
)

const markerName = "fir-backup.json"

var scpRemote = regexp.MustCompile(`^([A-Za-z0-9._-]+@)?[A-Za-z0-9][A-Za-z0-9.-]*:[^[:space:]]+$`)

type Store struct {
	directory string
	source    string
	id        string
}

// Init creates a new dedicated repository. Existing directories are never adopted.
func Init(ctx context.Context, directory string) (err error) {
	if err := os.Mkdir(directory, 0o700); err != nil {
		return fmt.Errorf("create new backup directory: %w", err)
	}
	directory, err = canonical(directory)
	if err != nil {
		return err
	}
	if _, err := runGit(ctx, directory, "init", "--initial-branch=main"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(directory, markerName), []byte("{\"format\":\"fir-project-backup\",\"version\":1}\n"), 0o600); err != nil {
		return fmt.Errorf("write backup marker: %w", err)
	}
	return nil
}

// Open never initializes repositories or discovers one in an ancestor directory.
func Open(ctx context.Context, directory, source string) (*Store, error) {
	directory, err := canonical(directory)
	if err != nil {
		return nil, fmt.Errorf("resolve backup directory: %w", err)
	}
	source, err = canonical(source)
	if err != nil {
		return nil, fmt.Errorf("resolve project directory: %w", err)
	}
	if within(directory, source) || within(source, directory) {
		return nil, fmt.Errorf("project and backup directories must be separate, not nested")
	}
	if err := checkRepository(ctx, directory); err != nil {
		return nil, err
	}
	project, err := content.LoadProject(source)
	if err != nil {
		return nil, fmt.Errorf("validate source project: %w", err)
	}
	return &Store{directory: directory, source: source, id: project.ID}, nil
}

// Snapshot must be serialized with application writes to the source project.
// The repository lock coordinates multiple Fir Project servers sharing a backup.
func (s *Store) Snapshot(ctx context.Context, sourceLock sync.Locker) (err error) {
	lock := filepath.Join(s.directory, ".git", "fir-backup.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		return fmt.Errorf("backup repository is busy or its lock needs inspection: %w", err)
	}
	defer func() {
		if cleanupErr := os.Remove(lock); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("release backup lock: %w", cleanupErr))
		}
	}()
	if err := checkRepository(ctx, s.directory); err != nil {
		return err
	}
	if err := s.bindSource(); err != nil {
		return err
	}
	target := filepath.Join("projects", s.id)
	staged, err := runGit(ctx, s.directory, "diff", "--cached", "--name-only", "-z")
	if err != nil {
		return err
	}
	for _, path := range strings.Split(strings.TrimSuffix(staged, "\x00"), "\x00") {
		if path != "" && path != markerName && !strings.HasPrefix(path, filepath.ToSlash(target)+"/") {
			return fmt.Errorf("backup index contains unrelated staged files; inspect it before retrying")
		}
	}
	stage, err := os.MkdirTemp(filepath.Join(s.directory, ".git"), "fir-stage-")
	if err != nil {
		return fmt.Errorf("create backup stage: %w", err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(stage); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove backup stage: %w", cleanupErr))
		}
	}()
	if err := func() error {
		sourceLock.Lock()
		defer sourceLock.Unlock()
		project, err := content.LoadProject(s.source)
		if err != nil {
			return fmt.Errorf("validate project before backup: %w", err)
		}
		if project.ID != s.id {
			return fmt.Errorf("project ID changed; restart and review backup configuration")
		}
		if err := copyProject(ctx, s.source, stage); err != nil {
			return err
		}
		if _, err := content.LoadProject(stage); err != nil {
			return fmt.Errorf("validate staged backup: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(s.directory, "projects"), 0o700); err != nil {
		return fmt.Errorf("create backup projects directory: %w", err)
	}
	destination := filepath.Join(s.directory, target)
	previous := stage + "-previous"
	hadPrevious := false
	if _, err := os.Lstat(destination); err == nil {
		if err := os.Rename(destination, previous); err != nil {
			return fmt.Errorf("retain previous snapshot: %w", err)
		}
		hadPrevious = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect previous snapshot: %w", err)
	}
	if err := os.Rename(stage, destination); err != nil {
		if hadPrevious {
			if restoreErr := os.Rename(previous, destination); restoreErr != nil {
				return errors.Join(err, fmt.Errorf("restore previous snapshot: %w", restoreErr))
			}
		}
		return fmt.Errorf("publish backup snapshot: %w", err)
	}
	// Committed history remains intact even if staging or committing now fails.
	if hadPrevious {
		defer func() {
			if cleanupErr := os.RemoveAll(previous); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("remove previous working snapshot: %w", cleanupErr))
			}
		}()
	}
	if _, err := runGit(ctx, s.directory, "add", "--force", "--", markerName, filepath.ToSlash(target)); err != nil {
		return err
	}
	changes, err := runGit(ctx, s.directory, "diff", "--cached", "--name-only", "-z")
	if err != nil {
		return err
	}
	if changes != "" {
		if _, err := runGit(ctx, s.directory, "commit", "-m", "Back up project "+s.id); err != nil {
			return err
		}
	}
	remotes, err := runGit(ctx, s.directory, "remote")
	if err != nil {
		return err
	}
	if strings.TrimSpace(remotes) == "" {
		return nil
	}
	if strings.TrimSpace(remotes) != "origin" {
		return fmt.Errorf("automatic backup supports only one remote named origin")
	}
	remote, err := runGit(ctx, s.directory, "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		return err
	}
	if !safeRemote(strings.TrimSpace(remote)) {
		return fmt.Errorf("remote must be a single HTTPS/SSH URL without embedded passwords or queries, or an absolute local path")
	}
	if _, err := runGit(ctx, s.directory, "push", "--porcelain", "--", "origin", "HEAD:refs/heads/main"); err != nil {
		return fmt.Errorf("remote push failed; local history is safe; check credentials, connectivity, and remote history: %w", err)
	}
	return nil
}

func checkRepository(ctx context.Context, directory string) error {
	for _, name := range []string{".git", markerName, "projects"} {
		info, err := os.Lstat(filepath.Join(directory, name))
		if errors.Is(err, os.ErrNotExist) && name == "projects" {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 ||
			(name == markerName && !info.Mode().IsRegular()) || (name != markerName && !info.IsDir()) {
			return fmt.Errorf("not a dedicated Fir Project backup repository")
		}
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("read backup directory: %w", err)
	}
	for _, entry := range entries {
		if entry.Name() != ".git" && entry.Name() != markerName && entry.Name() != "projects" {
			return fmt.Errorf("backup directory contains unrelated entries")
		}
	}
	if _, err := os.Lstat(filepath.Join(directory, "projects", ".gitattributes")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("backup repositories must not configure project-level Git attributes")
	}
	data, err := readLimited(filepath.Join(directory, markerName), 1024)
	if err != nil {
		return fmt.Errorf("invalid backup marker")
	}
	var marker struct {
		Format  string `json:"format"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(data, &marker); err != nil || marker.Format != "fir-project-backup" || marker.Version != 1 {
		return fmt.Errorf("invalid backup marker")
	}
	if info, err := os.Lstat(filepath.Join(directory, ".git", "info", "attributes")); err == nil && info.Size() != 0 {
		return fmt.Errorf("backup repositories must not configure Git attributes")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect Git attributes: %w", err)
	}
	if _, err := os.Lstat(filepath.Join(directory, ".git", "commondir")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("backup repositories must not share Git metadata with another repository")
	}
	top, err := runGit(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	actual, err := canonical(strings.TrimSpace(top))
	if err != nil || actual != directory {
		return fmt.Errorf("backup repository root does not match the configured directory")
	}
	branch, err := runGit(ctx, directory, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || strings.TrimSpace(branch) != "refs/heads/main" {
		return fmt.Errorf("backup repository must be on its main branch")
	}
	return nil
}

func (s *Store) bindSource() error {
	path := filepath.Join(s.directory, ".git", "fir-sources.json")
	sources := make(map[string]string)
	data, err := readLimited(path, 1<<20)
	if err == nil {
		if json.Unmarshal(data, &sources) != nil || sources == nil {
			return fmt.Errorf("invalid backup source registry")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read backup source registry: %w", err)
	}
	if previous, ok := sources[s.id]; ok {
		if previous != s.source {
			return fmt.Errorf("another source project already uses this project ID in the backup repository")
		}
		return nil
	}
	if _, err := os.Lstat(filepath.Join(s.directory, "projects", s.id)); err == nil {
		return fmt.Errorf("unregistered existing snapshot; review recovery before binding a source")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect existing backup snapshot: %w", err)
	}
	sources[s.id] = s.source
	encoded, err := json.MarshalIndent(sources, "", "  ")
	if err != nil {
		return fmt.Errorf("encode backup source registry: %w", err)
	}
	stage, err := os.CreateTemp(filepath.Dir(path), "fir-sources-")
	if err != nil {
		return fmt.Errorf("stage backup source registry: %w", err)
	}
	_, writeErr := stage.Write(encoded)
	closeErr := stage.Close()
	if writeErr != nil || closeErr != nil {
		cleanupErr := os.Remove(stage.Name())
		return fmt.Errorf("write backup source registry: %w", errors.Join(writeErr, closeErr, cleanupErr))
	}
	if err := os.Rename(stage.Name(), path); err != nil {
		cleanupErr := os.Remove(stage.Name())
		return fmt.Errorf("publish backup source registry: %w", errors.Join(err, cleanupErr))
	}
	return nil
}

func copyProject(ctx context.Context, source, destination string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return fmt.Errorf("open backup source: %w", err)
	}
	defer root.Close()
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("walk backup source: %w", walkErr)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil || !filepath.IsLocal(relative) {
			return fmt.Errorf("invalid backup source path")
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symbolic links are not allowed in backup source")
		}
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(destination, relative), 0o700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("backup source must contain only directories and regular files")
		}
		file, err := root.Open(relative)
		if err != nil {
			return fmt.Errorf("open source file: %w", err)
		}
		target, err := os.OpenFile(filepath.Join(destination, relative), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			file.Close()
			return fmt.Errorf("create snapshot file: %w", err)
		}
		size, copyErr := io.Copy(target, io.LimitReader(file, content.MaxAttachmentSize+1))
		sourceErr, targetErr := file.Close(), target.Close()
		if copyErr != nil || sourceErr != nil || targetErr != nil {
			return fmt.Errorf("copy snapshot file: %w", errors.Join(copyErr, sourceErr, targetErr))
		}
		if size > content.MaxAttachmentSize {
			return fmt.Errorf("backup file exceeds content size limit")
		}
		return nil
	})
}

func safeRemote(value string) bool {
	if value == "" || strings.ContainsAny(value, "\r\n\t") {
		return false
	}
	if filepath.IsAbs(value) {
		return true
	}
	if strings.Contains(value, " ") {
		return false
	}
	parsed, err := url.Parse(value)
	if err == nil && (parsed.Scheme == "https" || parsed.Scheme == "ssh") &&
		parsed.Hostname() != "" && !strings.HasPrefix(parsed.Hostname(), "-") &&
		parsed.RawQuery == "" && parsed.Fragment == "" {
		if parsed.User == nil {
			return true
		}
		_, hasPassword := parsed.User.Password()
		return parsed.Scheme == "ssh" && !hasPassword
	}
	return !strings.Contains(value, "://") && !strings.Contains(value, "::") && scpRemote.MatchString(value)
}

func canonical(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

func within(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	return err == nil && (relative == "." || filepath.IsLocal(relative))
}

func readLimited(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		return nil, errors.Join(readErr, closeErr)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("backup metadata exceeds size limit")
	}
	return data, nil
}

type gitOutput struct{ buffer bytes.Buffer }

func (b *gitOutput) Write(value []byte) (int, error) {
	if b.buffer.Len()+len(value) > 4<<20 {
		return 0, fmt.Errorf("Git output exceeds 4 MiB")
	}
	return b.buffer.Write(value)
}

func runGit(ctx context.Context, directory string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	options := []string{
		"-C", directory, "-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.attributesFile=" + os.DevNull, "-c", "core.fsmonitor=false",
		"-c", "core.autocrlf=false",
		"-c", "http.sslVerify=true", "-c", "http.followRedirects=false",
		"-c", "commit.gpgsign=false", "-c", "core.sshCommand=ssh -o BatchMode=yes -o StrictHostKeyChecking=yes",
	}
	command := exec.CommandContext(ctx, "git", append(options, args...)...)
	command.WaitDelay = time.Second
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if !strings.HasPrefix(key, "GIT_") && key != "GCM_INTERACTIVE" {
			command.Env = append(command.Env, value)
		}
	}
	command.Env = append(command.Env,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0",
		"GIT_ALLOW_PROTOCOL=https:ssh:file", "GCM_INTERACTIVE=Never",
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Fir Project", "GIT_AUTHOR_EMAIL=firproject@localhost",
		"GIT_COMMITTER_NAME=Fir Project", "GIT_COMMITTER_EMAIL=firproject@localhost",
	)
	var output gitOutput
	command.Stdout = &output
	// Remote output can contain credentials or private provider responses.
	command.Stderr = io.Discard
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("git %s failed: %w", args[0], err)
	}
	return output.buffer.String(), nil
}
