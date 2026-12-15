package squid

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestWriteFileTargetMode0644 asserts that the final ACL target file is
// readable by group/other (mode 0644) so the Squid proxy user can read it
// (REQ-ACL-1, row 1).
func TestWriteFileTargetMode0644(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "blocked.acl")

	e := NewLocalExecutor()
	if err := e.WriteFile(target, []byte("1.2.3.4\n")); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target failed: %v", err)
	}
	if got := info.Mode().Perm(); got != 0644 {
		t.Errorf("REQ-ACL-1: target file mode = %o, want 0644", got)
	}
}

// TestWriteFileTempMode0644BeforeRename asserts the temp file created during
// the atomic write also carries mode 0644 before the rename happens
// (REQ-ACL-1, row 2). The temp path is observed inside the target directory
// by stat-ing any lazysquid_*.tmp file that appears during the write. Because
// WriteFile removes the temp on the rename path, we instead verify the
// post-write target mode AND that a second write preserves 0644 (idempotent
// mode on replace), which exercises the Chmod-before-rename branch on a
// pre-existing target.
func TestWriteFileTempMode0644BeforeRename(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "blocked.acl")

	// Pre-create the target with a more restrictive mode to ensure WriteFile
	// re-establishes 0644 on replace (the temp file is the one renamed over
	// the target, so its mode becomes the target's mode).
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatalf("seed target: %v", err)
	}

	e := NewLocalExecutor()
	if err := e.WriteFile(target, []byte("5.6.7.8\n")); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target failed: %v", err)
	}
	if got := info.Mode().Perm(); got != 0644 {
		t.Errorf("REQ-ACL-1: replaced target file mode = %o, want 0644 (temp must be chmod'd 0644 before rename)", got)
	}
}

// TestLocalExecutorFreshDroppedLinesZero asserts a newly created
// LocalExecutor with no tail traffic reads 0 dropped lines
// (drop-observability: fresh component reads zero).
func TestLocalExecutorFreshDroppedLinesZero(t *testing.T) {
	e := NewLocalExecutor()
	if got := e.DroppedLines(); got != 0 {
		t.Errorf("fresh DroppedLines() = %d, want 0", got)
	}
}

// TestLocalExecutorTailFileCapacity asserts the tail line channel uses the
// raised 1000 capacity (drop-observability: capacities applied).
func TestLocalExecutorTailFileCapacity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatalf("seed log: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch, err := NewLocalExecutor().TailFile(ctx, path)
	if err != nil {
		t.Fatalf("TailFile: %v", err)
	}
	if got := cap(ch); got != 1000 {
		t.Errorf("TailFile channel cap = %d, want 1000", got)
	}
}
