// Package checkkit provides the shared engine for a single-entry AST/Schema checker:
// file walking, AST cache, inline allow parsing with lazy-reason & unused detection,
// ratchet baselines, and zero-file guards.
package checkkit

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrEmptyScope signals exit code 2 when a rule matches zero files.
var ErrEmptyScope = errors.New("rule scope matched zero files")

// AllowDirectivePrefix is the unified inline exemption comment prefix.
const AllowDirectivePrefix = "//projcheck:allow "

var lazyReasons = map[string]bool{
	"todo": true, "fixme": true, "temp": true, "tmp": true,
	"临时": true, "待修": true, "先跳过": true,
}

// File holds metadata and cached source for a scanned file.
type File struct {
	Abs  string
	Rel  string
	Data []byte
}

// Finding represents one rule violation.
type Finding struct {
	Rule    string
	File    string
	Line    int
	Message string
}

// String formats a machine- and agent-readable diagnostic line.
func (f Finding) String() string {
	return fmt.Sprintf("%s:%d [%s] %s", f.File, f.Line, f.Rule, f.Message)
}

type allowEntry struct {
	rule   string
	line   int
	reason string
	used   bool
}

// Context caches parsed Go files and inline allow directives across all rules.
type Context struct {
	Root   string
	FSet   *token.FileSet
	files  []*File
	asts   map[string]*ast.File
	allows map[string][]*allowEntry
}

// Load walks root, skipping .git/vendor and generated Go files.
func Load(root string) (*Context, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve root %q: %w", root, err)
	}
	ctx := &Context{
		Root:   absRoot,
		FSet:   token.NewFileSet(),
		asts:   make(map[string]*ast.File),
		allows: make(map[string][]*allowEntry),
	}
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %q: %w", path, err)
		}
		if isGenerated(data) {
			return nil
		}
		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return err
		}
		ctx.files = append(ctx.files, &File{
			Abs:  path,
			Rel:  filepath.ToSlash(rel),
			Data: data,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ctx, nil
}

func isGenerated(data []byte) bool {
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	return bytes.Contains(head, []byte("Code generated")) && bytes.Contains(head, []byte("DO NOT EDIT"))
}

// All returns all non-generated Go files under Root.
func (c *Context) All() []*File { return c.files }

// ParseGo parses and caches the Go AST and inline allow directives for f.
func (c *Context) ParseGo(f *File) (*ast.File, []Finding, error) {
	if cached, ok := c.asts[f.Rel]; ok {
		return cached, nil, nil
	}
	parsed, err := parser.ParseFile(c.FSet, f.Abs, f.Data, parser.ParseComments)
	if err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", f.Rel, err)
	}
	c.asts[f.Rel] = parsed

	var directiveErrs []Finding
	for _, cg := range parsed.Comments {
		for _, cm := range cg.List {
			text := strings.TrimSpace(cm.Text)
			if !strings.HasPrefix(text, AllowDirectivePrefix) {
				continue
			}
			line := c.FSet.Position(cm.Pos()).Line
			rest := strings.TrimSpace(strings.TrimPrefix(text, AllowDirectivePrefix))
			parts := strings.SplitN(rest, " ", 2)
			ruleID := strings.TrimSpace(parts[0])
			reason := ""
			if len(parts) == 2 {
				reason = strings.TrimSpace(parts[1])
			}
			if ruleID == "" || reason == "" {
				directiveErrs = append(directiveErrs, Finding{
					Rule:    "allow/syntax",
					File:    f.Rel,
					Line:    line,
					Message: "allow directive requires '<rule-id> <non-empty architectural reason>'",
				})
				continue
			}
			if lazyReasons[strings.ToLower(reason)] {
				directiveErrs = append(directiveErrs, Finding{
					Rule:    "allow/lazy-reason",
					File:    f.Rel,
					Line:    line,
					Message: fmt.Sprintf("placeholder allow reason %q is forbidden; state the concrete architectural reason", reason),
				})
				continue
			}
			c.allows[f.Rel] = append(c.allows[f.Rel], &allowEntry{
				rule:   ruleID,
				line:   line,
				reason: reason,
			})
		}
	}
	return parsed, directiveErrs, nil
}

// IsAllowed checks whether ruleID is exempted on line or line-1 and marks the directive used.
func (c *Context) IsAllowed(rel, ruleID string, line int) bool {
	for _, a := range c.allows[rel] {
		if a.rule == ruleID && (a.line == line || a.line == line-1) {
			a.used = true
			return true
		}
	}
	return false
}

// UnusedAllows returns findings for any allow directive targeting executedRules that never matched.
func (c *Context) UnusedAllows(executedRules map[string]bool) []Finding {
	var out []Finding
	for rel, list := range c.allows {
		for _, a := range list {
			if !executedRules[a.rule] {
				continue
			}
			if !a.used {
				out = append(out, Finding{
					Rule:    "allow/unused",
					File:    rel,
					Line:    a.line,
					Message: fmt.Sprintf("unused allow directive for rule %q; remove stale comment", a.rule),
				})
			}
		}
	}
	return out
}

// ApplyRatchet compares per-file finding counts against a ratchet baseline map[relPath]maxHits.
// It flags both new violations exceeding the ceiling and stale ceilings that can be tightened.
func ApplyRatchet(ruleID string, findings []Finding, baseline map[string]int) []Finding {
	byFile := make(map[string][]Finding)
	for _, f := range findings {
		byFile[f.File] = append(byFile[f.File], f)
	}

	var out []Finding
	for file, list := range byFile {
		limit := baseline[file]
		if len(list) > limit {
			out = append(out, list[limit:]...)
		}
	}
	for file, limit := range baseline {
		actual := len(byFile[file])
		if actual < limit {
			out = append(out, Finding{
				Rule:    ruleID + "/stale-baseline",
				File:    file,
				Line:    1,
				Message: fmt.Sprintf("ratchet baseline is %d but actual hits dropped to %d; shrink or remove baseline entry", limit, actual),
			})
		}
	}
	return out
}
