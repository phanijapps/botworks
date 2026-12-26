package connectorworker

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const maxGitScratchBytes = 64 << 20

func gitPackageCommand(ctx context.Context, args ...string) *exec.Cmd {
	args = append([]string{"-c", "http.followRedirects=false", "-c", "core.hooksPath=" + os.DevNull}, args...)
	command := exec.CommandContext(ctx, "git", args...)
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_SYSTEM=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https",
	}
	if ca := os.Getenv("GIT_SSL_CAINFO"); ca != "" {
		command.Env = append(command.Env, "GIT_SSL_CAINFO="+ca)
	}
	command.Stderr = io.Discard
	return command
}

func fetchConnectorPackage(ctx context.Context, home, source string) ([]packageFile, packageDescriptor, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	root := filepath.Join(home, "data", "connectors")
	temp, err := os.MkdirTemp(root, "git-review-")
	if err != nil {
		return nil, packageDescriptor{}, "", err
	}
	defer func() {
		if err := os.RemoveAll(temp); err != nil {
			log.Print("connector Git review could not clean its temporary directory")
		}
	}()
	repository := filepath.Join(temp, "source")
	if err := cloneConnectorSource(ctx, source, repository); err != nil {
		if errors.Is(err, ErrPackageInvalid) {
			return nil, packageDescriptor{}, "", err
		}
		return nil, packageDescriptor{}, "", ErrPackageFetch
	}
	raw, err := gitPackageCommand(ctx, "--git-dir="+repository, "rev-parse", "--verify", "HEAD^{commit}").Output()
	commit := strings.TrimSpace(string(raw))
	if err != nil || !commitPattern.MatchString(commit) {
		return nil, packageDescriptor{}, "", ErrPackageFetch
	}
	export := gitPackageCommand(ctx, "--git-dir="+repository, "archive", "--format=tar", commit)
	stream, err := export.StdoutPipe()
	if err != nil {
		return nil, packageDescriptor{}, "", ErrPackageFetch
	}
	if err := export.Start(); err != nil {
		return nil, packageDescriptor{}, "", ErrPackageFetch
	}
	files, descriptor, err := readPackage(stream)
	if err != nil {
		cancel()
		return nil, packageDescriptor{}, "", errors.Join(err, export.Wait())
	}
	// tar.Reader stops at the tar terminator. Drain any remaining blocks so
	// the child can exit even when the archive is larger than its stdout pipe.
	if _, err := io.Copy(io.Discard, stream); err != nil {
		cancel()
		return nil, packageDescriptor{}, "", errors.Join(ErrPackageFetch, export.Wait())
	}
	if err := export.Wait(); err != nil {
		return nil, packageDescriptor{}, "", ErrPackageFetch
	}
	return files, descriptor, commit, nil
}

func cloneConnectorSource(ctx context.Context, source, repository string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	command := gitPackageCommand(ctx, "clone", "--bare", "--depth=1", "--no-tags", "--no-recurse-submodules", "--", source, repository)
	if err := command.Start(); err != nil {
		return err
	}
	finished := make(chan error, 1)
	go func() { finished <- command.Wait() }()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-finished:
			if err == nil && gitScratchOversize(repository) {
				return ErrPackageInvalid
			}
			return err
		case <-tick.C:
			if gitScratchOversize(repository) {
				cancel()
				return errors.Join(ErrPackageInvalid, <-finished)
			}
		case <-ctx.Done():
			return errors.Join(ctx.Err(), <-finished)
		}
	}
}

func gitScratchOversize(repository string) bool {
	var total int64
	err := filepath.WalkDir(repository, func(_ string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			// Git may rename a pack while the limit check is walking it.
			return nil
		}
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		total += info.Size()
		if total > maxGitScratchBytes {
			return ErrPackageInvalid
		}
		return nil
	})
	return err != nil
}
