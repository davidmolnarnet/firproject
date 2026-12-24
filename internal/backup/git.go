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
	"github.com/davidmolnarnet/firproject/internal/fsutil"
)

const markerName = "fir-backup.json"

// ErrRecoveryRequired indicates that backup data needs operator review.
var ErrRecoveryRequired = errors.New("backup requires manual recovery")

// ErrInterruptedBackup indicates that recovery entries need operator review.
var ErrInterruptedBackup = fmt.Errorf("%w: possible interrupted backup", ErrRecoveryRequired)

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
	project, err := content.LoadProject(source)
	if err != nil {
		return nil, fmt.Errorf("validate source project: %w", err)
	}
	directory, err = canonical(directory)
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
	return &Store{directory: directory, source: source, id: project.ID}, nil
}

// Snapshot must be serialized with application writes to the source project.
// The repository lock coordinates multiple Fir Project servers sharing a backup.
func (s *Store) Snapshot(ctx context.Context, sourceLock sync.Locker) (err error) {
	return s.snapshotWithSync(ctx, sourceLock, fsutil.SyncDirectory)
}

func (s *Store) snapshotWithSync(ctx context.Context, sourceLock sync.Locker, syncDir func(*os.Root, string) error) (err error) {
	lock := filepath.Join(s.directory, ".git", "fir-backup.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		return fmt.Errorf("backup repository is busy or its lock needs inspection: %w", err)
	}
	lockInfo, err := os.Lstat(lock)
	if err != nil {
		return fmt.Errorf("%w: inspect created backup lock; lock needs inspection: %w", ErrRecoveryRequired, err)
	}
	if !lockInfo.IsDir() {
		return fmt.Errorf("%w: created backup lock was replaced; lock needs inspection", ErrRecoveryRequired)
	}
	defer func() {
		info, inspectErr := os.Lstat(lock)
		if inspectErr != nil {
			err = errors.Join(err, fmt.Errorf("%w: inspect backup lock before release: %w", ErrRecoveryRequired, inspectErr))
		} else if !info.IsDir() || !os.SameFile(info, lockInfo) {
			err = errors.Join(err, fmt.Errorf("%w: backup lock was replaced; inspect it before removal", ErrRecoveryRequired))
		} else if removeErr := os.Remove(lock); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("%w: release backup lock: %w", ErrRecoveryRequired, removeErr))
		}
	}()
	if err := checkRepository(ctx, s.directory); err != nil {
		return err
	}
	if err := checkInterruptedBackup(s.directory); err != nil {
		return err
	}
	if err := s.bindSource(); err != nil {
		return err
	}
	target := filepath.Join("projects", s.id)
	staged, err := runGit(ctx, s.directory, "diff", "--cached", "--no-renames", "--name-only", "-z")
	if err != nil {
		return err
	}
	hasPending := false
	for _, path := range strings.Split(strings.TrimSuffix(staged, "\x00"), "\x00") {
		if path != "" && path != markerName && !strings.HasPrefix(path, filepath.ToSlash(target)+"/") {
			return fmt.Errorf("backup index contains unrelated staged files; inspect it before retrying")
		}
		if strings.HasPrefix(path, filepath.ToSlash(target)+"/") {
			hasPending = true
		}
	}
	if err := s.commitPendingSnapshot(ctx, target, hasPending); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Join(s.directory, ".git"), "fir-stage-")
	if err != nil {
		return fmt.Errorf("create backup stage: %w", err)
	}
	stageInfo, err := os.Lstat(stage)
	if err != nil {
		return fmt.Errorf("%w: inspect created backup stage before recovery: %w", ErrInterruptedBackup, err)
	}
	if !stageInfo.IsDir() {
		return fmt.Errorf("%w: created backup stage was replaced; inspect it before recovery", ErrInterruptedBackup)
	}
	stagePublished := false
	defer func() {
		if !stagePublished {
			if cleanupErr := removeOwnedBackupStage(stage, stageInfo); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("remove backup stage: %w", cleanupErr))
			}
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
		if err := checkBackupStage(stage, stageInfo); err != nil {
			return err
		}
		if err := copyProject(ctx, s.source, stage, syncDir); err != nil {
			return err
		}
		if err := checkBackupStage(stage, stageInfo); err != nil {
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
	if err := ctx.Err(); err != nil {
		return err
	}
	destination := filepath.Join(s.directory, target)
	previous := stage + "-previous"
	if _, err := os.Lstat(previous); err == nil {
		return fmt.Errorf("%w: previous backup stage already exists; inspect it before recovery", ErrInterruptedBackup)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect previous backup stage: %w", err)
	}
	if err := checkBackupStage(stage, stageInfo); err != nil {
		return err
	}
	hadPrevious := false
	var previousInfo os.FileInfo
	if previousInfo, err = os.Lstat(destination); err == nil {
		if err := os.Rename(destination, previous); err != nil {
			return fmt.Errorf("retain previous snapshot: %w", err)
		}
		hadPrevious = true
		if err := checkBackupStage(previous, previousInfo); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect previous snapshot: %w", err)
	}
	if err := os.Rename(stage, destination); err != nil {
		if hadPrevious {
			if checkErr := checkBackupStage(previous, previousInfo); checkErr != nil {
				return errors.Join(fmt.Errorf("publish backup snapshot: %w", err), checkErr)
			}
			if restoreErr := os.Rename(previous, destination); restoreErr != nil {
				return errors.Join(fmt.Errorf("publish backup snapshot: %w", err), fmt.Errorf("restore previous snapshot: %w", restoreErr))
			}
		}
		return fmt.Errorf("publish backup snapshot: %w", err)
	}
	stagePublished = true
	// Committed history remains intact even if staging or committing now fails.
	if hadPrevious {
		defer func() {
			if cleanupErr := removeOwnedBackupStage(previous, previousInfo); cleanupErr != nil {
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

func checkBackupStage(path string, expected os.FileInfo) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("%w: inspect backup stage before recovery: %w", ErrInterruptedBackup, err)
	}
	if !info.IsDir() || !os.SameFile(info, expected) {
		return fmt.Errorf("%w: backup stage was replaced; inspect it before recovery", ErrInterruptedBackup)
	}
	return nil
}

func removeOwnedBackupStage(path string, expected os.FileInfo) error {
	return removeOwnedBackupStageWith(path, expected, os.RemoveAll)
}

func removeOwnedBackupStageWith(path string, expected os.FileInfo, remove func(string) error) error {
	if err := checkBackupStage(path, expected); err != nil {
		return err
	}
	if err := remove(path); err != nil {
		return fmt.Errorf("%w: remove backup stage: %w", ErrInterruptedBackup, err)
	}
	return nil
}

func checkInterruptedBackup(directory string) error {
	entries, err := os.ReadDir(filepath.Join(directory, ".git"))
	if err != nil {
		return fmt.Errorf("inspect backup recovery entries: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "fir-stage-") || strings.HasPrefix(name, "fir-sources-") {
			return fmt.Errorf("%w at %q; stop backup writers and inspect and preserve the entry before recovery", ErrInterruptedBackup, filepath.Join(".git", name))
		}
	}
	return nil
}

func (s *Store) commitPendingSnapshot(ctx context.Context, target string, staged bool) error {
	destination := filepath.Join(s.directory, target)
	if _, err := os.Lstat(destination); err == nil {
		project, err := content.LoadProject(destination)
		if err != nil {
			return fmt.Errorf("%w: validate pending backup snapshot before retrying: %w", ErrRecoveryRequired, err)
		}
		if project.ID != s.id {
			return fmt.Errorf("%w: pending backup snapshot has a different project ID; inspect it before retrying", ErrRecoveryRequired)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect pending backup snapshot: %w", err)
	}
	gitPath := filepath.ToSlash(target)
	unstaged, err := runGit(ctx, s.directory, "diff", "--no-renames", "--name-only", "-z", "--", gitPath)
	if err != nil {
		return err
	}
	untracked, err := runGit(ctx, s.directory, "ls-files", "--others", "-z", "--", gitPath)
	if err != nil {
		return err
	}
	if !staged && unstaged == "" && untracked == "" {
		return nil
	}
	if staged && (unstaged != "" || untracked != "") {
		return fmt.Errorf("%w: pending backup snapshot has both staged and unstaged content; stop backup writers and inspect both before retrying", ErrRecoveryRequired)
	}
	if _, err := os.Lstat(destination); err != nil {
		return fmt.Errorf("%w: inspect pending backup snapshot before retrying: %w", ErrRecoveryRequired, err)
	}
	if _, err := runGit(ctx, s.directory, "add", "--force", "--", markerName, gitPath); err != nil {
		return err
	}
	changes, err := runGit(ctx, s.directory, "diff", "--cached", "--no-renames", "--name-only", "-z")
	if err != nil {
		return err
	}
	if changes != "" {
		if _, err := runGit(ctx, s.directory, "commit", "-m", "Back up project "+s.id); err != nil {
			return err
		}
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
	return publishBackupSourceRegistry(stage, path, encoded)
}

func publishBackupSourceRegistry(stage *os.File, path string, encoded []byte) (err error) {
	stageInfo, err := stage.Stat()
	if err != nil {
		return errors.Join(fmt.Errorf("%w: inspect backup source registry stage before recovery: %w", ErrInterruptedBackup, err), stage.Close())
	}
	cleanup := true
	defer func() {
		if cleanup {
			if cleanupErr := removeOwnedRegistryStage(stage.Name(), stageInfo); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("remove backup source registry stage: %w", cleanupErr))
			}
		}
	}()
	_, writeErr := stage.Write(encoded)
	var syncErr error
	if writeErr == nil {
		if err := stage.Sync(); err != nil {
			syncErr = fmt.Errorf("sync backup source registry: %w", err)
		}
	}
	closeErr := stage.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		return fmt.Errorf("write backup source registry: %w", errors.Join(writeErr, syncErr, closeErr))
	}
	if err := checkRegistryStage(stage.Name(), stageInfo); err != nil {
		cleanup = false
		return err
	}
	if err := os.Rename(stage.Name(), path); err != nil {
		return fmt.Errorf("publish backup source registry: %w", err)
	}
	cleanup = false
	return nil
}

func checkRegistryStage(path string, expected os.FileInfo) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("%w: inspect backup source registry stage before recovery: %w", ErrInterruptedBackup, err)
	}
	if !info.Mode().IsRegular() || !os.SameFile(info, expected) {
		return fmt.Errorf("%w: backup source registry stage was replaced; inspect it before recovery", ErrInterruptedBackup)
	}
	return nil
}

func removeOwnedRegistryStage(path string, expected os.FileInfo) error {
	if err := checkRegistryStage(path, expected); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("%w: remove backup source registry stage: %w", ErrInterruptedBackup, err)
	}
	return nil
}

func copyProject(ctx context.Context, source, destination string, syncDir func(*os.Root, string) error) (err error) {
	root, err := os.OpenRoot(source)
	if err != nil {
		return fmt.Errorf("open backup source: %w", err)
	}
	defer func() {
		err = errors.Join(err, root.Close())
	}()
	if err := os.MkdirAll(destination, 0o700); err != nil {
		return fmt.Errorf("create backup stage: %w", err)
	}
	destinationRoot, err := os.OpenRoot(destination)
	if err != nil {
		return fmt.Errorf("open backup stage: %w", err)
	}
	defer func() {
		err = errors.Join(err, destinationRoot.Close())
	}()
	var directories []string
	err = filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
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
		if relative == content.ProjectLockName {
			if !entry.IsDir() {
				return fmt.Errorf("project server lock must be an empty directory")
			}
			contents, err := os.ReadDir(path)
			if err != nil {
				return fmt.Errorf("inspect project server lock: %w", err)
			}
			if len(contents) != 0 {
				return fmt.Errorf("project server lock must be an empty directory")
			}
			return filepath.SkipDir
		}
		if entry.IsDir() {
			if err := os.MkdirAll(filepath.Join(destination, relative), 0o700); err != nil {
				return err
			}
			directories = append(directories, relative)
			return nil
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
			return fmt.Errorf("create snapshot file: %w", errors.Join(err, file.Close()))
		}
		if err := copySnapshotFile(ctx, file, target); err != nil {
			return fmt.Errorf("copy snapshot file: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := len(directories) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := syncDir(destinationRoot, directories[i]); err != nil {
			return fmt.Errorf("sync staged backup directory %q: %w", directories[i], err)
		}
	}
	return ctx.Err()
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func copySnapshotFile(ctx context.Context, source io.ReadCloser, target interface {
	io.Writer
	Sync() error
	Close() error
}) error {
	size, copyErr := io.Copy(target, contextReader{ctx: ctx, reader: io.LimitReader(source, content.MaxAttachmentSize+1)})
	if copyErr == nil && size > content.MaxAttachmentSize {
		copyErr = fmt.Errorf("backup file exceeds content size limit")
	}
	sourceErr := source.Close()
	var syncErr error
	if copyErr == nil && sourceErr == nil && ctx.Err() == nil {
		if err := target.Sync(); err != nil {
			syncErr = fmt.Errorf("sync snapshot file: %w", err)
		}
	}
	closeErr := target.Close()
	return errors.Join(copyErr, sourceErr, syncErr, closeErr, ctx.Err())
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
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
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
