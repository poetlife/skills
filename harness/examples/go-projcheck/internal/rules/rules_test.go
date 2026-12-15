package rules_test

import (
	"os"
	"path/filepath"
	"testing"

	"example.com/go-projcheck/internal/checkkit"
	"example.com/go-projcheck/internal/rules"
)

func writeTempRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	return dir
}

func TestBareGoMustRecoverAndAllowValidation(t *testing.T) {
	dir := writeTempRepo(t, map[string]string{
		"worker.go": `package sample

func start() {
	go func() {
		defer func() { _ = recover() }()
	}()

	//projcheck:allow ctx/bare-go-must-recover handled by outer supervisor
	go runExternal()

	go func() {
		// missing recover -> must be flagged
	}()

	//projcheck:allow ctx/bare-go-must-recover todo
	go func() {}()
}

func runExternal() {}
`,
	})
	ctx, err := checkkit.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	findings, err := rules.CheckBareGoMustRecover(ctx)
	if err != nil {
		t.Fatalf("CheckBareGoMustRecover: %v", err)
	}
	// Expect: 1 lazy-reason directive error + 2 bare-go violations (lines 11 and 16).
	var lazyCount, bareCount int
	for _, f := range findings {
		switch f.Rule {
		case "allow/lazy-reason":
			lazyCount++
		case "ctx/bare-go-must-recover":
			bareCount++
		}
	}
	if lazyCount != 1 || bareCount != 2 {
		t.Fatalf("got lazy=%d bare=%d (findings=%v), want lazy=1 bare=2", lazyCount, bareCount, findings)
	}
	if unused := ctx.UnusedAllows(map[string]bool{"ctx/bare-go-must-recover": true}); len(unused) != 0 {
		t.Fatalf("expected 0 unused allows, got %v", unused)
	}
}

func TestUnusedInternalIfaceMethod(t *testing.T) {
	dir := writeTempRepo(t, map[string]string{
		"internal/repo/api.go": `package repo
type Store interface {
	ActiveMethod()
	ZombieMethod()
}
`,
		"internal/service/svc.go": `package service
import "example/internal/repo"
func run(s repo.Store) { s.ActiveMethod() }
`,
	})
	ctx, err := checkkit.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	findings, err := rules.CheckUnusedInternalIfaceMethod(ctx)
	if err != nil {
		t.Fatalf("CheckUnusedInternalIfaceMethod: %v", err)
	}
	if len(findings) != 1 || findings[0].Rule != "dead/unused-internal-iface-method" {
		t.Fatalf("expected 1 dead interface method finding, got %v", findings)
	}
}

func TestNoBareErrPassthroughWithRatchetBaseline(t *testing.T) {
	dir := writeTempRepo(t, map[string]string{
		"svc.go": `package sample
import "fmt"
func bad(err error) error {
	if err != nil {
		return err
	}
	return nil
}
func good(err error) error {
	if err != nil {
		return fmt.Errorf("load user: %w", err)
	}
	return nil
}
`,
	})
	ctx, err := checkkit.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	raw, err := rules.CheckNoBareErrPassthrough(ctx)
	if err != nil {
		t.Fatalf("CheckNoBareErrPassthrough: %v", err)
	}
	if len(raw) != 1 {
		t.Fatalf("expected 1 raw finding, got %v", raw)
	}

	// Exact baseline passes.
	if got := checkkit.ApplyRatchet("obs/no-bare-err-passthrough", raw, map[string]int{"svc.go": 1}); len(got) != 0 {
		t.Fatalf("expected 0 findings with matching baseline, got %v", got)
	}
	// Stale baseline (2 > 1 actual) must fail so ceilings always shrink.
	got := checkkit.ApplyRatchet("obs/no-bare-err-passthrough", raw, map[string]int{"svc.go": 2})
	if len(got) != 1 || got[0].Rule != "obs/no-bare-err-passthrough/stale-baseline" {
		t.Fatalf("expected stale-baseline finding, got %v", got)
	}
}
