// Package rules implements three high-ROI AST guardrail examples built on checkkit.
package rules

import (
	"fmt"
	"go/ast"
	"path"
	"strings"

	"example.com/go-projcheck/internal/checkkit"
)

// Rule defines a registered static check.
type Rule struct {
	ID          string
	Description string
	Run         func(ctx *checkkit.Context) ([]checkkit.Finding, error)
}

// All returns the ordered rule registry.
func All() []Rule {
	return []Rule{
		{
			ID:          "ctx/bare-go-must-recover",
			Description: "every bare go statement must install a top-level defer recover()",
			Run:         CheckBareGoMustRecover,
		},
		{
			ID:          "dead/unused-internal-iface-method",
			Description: "internal/ interface methods with zero production callers must be removed",
			Run:         CheckUnusedInternalIfaceMethod,
		},
		{
			ID:          "obs/no-bare-err-passthrough",
			Description: "if err != nil blocks must wrap error context instead of returning bare err",
			Run:         CheckNoBareErrPassthrough,
		},
	}
}

// CheckBareGoMustRecover flags any `go ...` statement lacking a top-level defer recover().
func CheckBareGoMustRecover(ctx *checkkit.Context) ([]checkkit.Finding, error) {
	const ruleID = "ctx/bare-go-must-recover"
	matched := 0
	var out []checkkit.Finding

	for _, f := range ctx.All() {
		if strings.HasSuffix(f.Rel, "_test.go") {
			continue
		}
		matched++
		af, dirErrs, err := ctx.ParseGo(f)
		if err != nil {
			return nil, err
		}
		out = append(out, dirErrs...)

		ast.Inspect(af, func(n ast.Node) bool {
			gs, ok := n.(*ast.GoStmt)
			if !ok {
				return true
			}
			line := ctx.FSet.Position(gs.Pos()).Line
			if ctx.IsAllowed(f.Rel, ruleID, line) {
				return true
			}
			fl, isLit := gs.Call.Fun.(*ast.FuncLit)
			if !isLit || !hasTopLevelDeferRecover(fl.Body) {
				out = append(out, checkkit.Finding{
					Rule:    ruleID,
					File:    f.Rel,
					Line:    line,
					Message: "bare goroutine lacks top-level `defer func() { if r := recover(); r != nil { ... } }()` (or use SafeGo wrapper)",
				})
			}
			return true
		})
	}
	if matched == 0 {
		return nil, fmt.Errorf("%s: %w", ruleID, checkkit.ErrEmptyScope)
	}
	return out, nil
}

func hasTopLevelDeferRecover(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	for _, stmt := range body.List {
		ds, ok := stmt.(*ast.DeferStmt)
		if !ok {
			continue
		}
		found := false
		ast.Inspect(ds.Call, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "recover" {
				found = true
				return false
			}
			return true
		})
		if found {
			return true
		}
	}
	return false
}

// CheckUnusedInternalIfaceMethod flags internal/ interface methods never selected in production code.
func CheckUnusedInternalIfaceMethod(ctx *checkkit.Context) ([]checkkit.Finding, error) {
	const ruleID = "dead/unused-internal-iface-method"
	type decl struct {
		file  string
		line  int
		iface string
		name  string
	}
	used := make(map[string]bool)
	var decls []decl
	matched := 0

	for _, f := range ctx.All() {
		if strings.HasSuffix(f.Rel, "_test.go") {
			continue
		}
		matched++
		af, dirErrs, err := ctx.ParseGo(f)
		if err != nil {
			return nil, err
		}
		if len(dirErrs) > 0 {
			// Directive syntax errors are already reported once by CheckBareGoMustRecover
			// when running all rules; keep per-rule standalone runs self-sufficient.
		}

		// Collect all selector expressions in non-test code.
		ast.Inspect(af, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				used[sel.Sel.Name] = true
			}
			return true
		})

		if !isInternalIfaceFile(f.Rel) {
			continue
		}
		for _, d := range af.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				it, ok := ts.Type.(*ast.InterfaceType)
				if !ok || it.Methods == nil {
					continue
				}
				for _, m := range it.Methods.List {
					for _, name := range m.Names {
						decls = append(decls, decl{
							file:  f.Rel,
							line:  ctx.FSet.Position(name.Pos()).Line,
							iface: ts.Name.Name,
							name:  name.Name,
						})
					}
				}
			}
		}
	}
	if matched == 0 {
		return nil, fmt.Errorf("%s: %w", ruleID, checkkit.ErrEmptyScope)
	}

	var out []checkkit.Finding
	for _, d := range decls {
		if used[d.name] || ctx.IsAllowed(d.file, ruleID, d.line) {
			continue
		}
		out = append(out, checkkit.Finding{
			Rule:    ruleID,
			File:    d.file,
			Line:    d.line,
			Message: fmt.Sprintf("interface method %s.%s has zero production callers; remove dead contract", d.iface, d.name),
		})
	}
	return out, nil
}

func isInternalIfaceFile(rel string) bool {
	if !strings.Contains(rel, "internal/") {
		return false
	}
	base := path.Base(rel)
	if base == "memory.go" || strings.Contains(rel, "/memory/") {
		return false
	}
	return true
}

// CheckNoBareErrPassthrough flags `if err != nil { return ..., err }` without context wrapping.
func CheckNoBareErrPassthrough(ctx *checkkit.Context) ([]checkkit.Finding, error) {
	const ruleID = "obs/no-bare-err-passthrough"
	matched := 0
	var out []checkkit.Finding

	for _, f := range ctx.All() {
		if strings.HasSuffix(f.Rel, "_test.go") {
			continue
		}
		matched++
		af, _, err := ctx.ParseGo(f)
		if err != nil {
			return nil, err
		}
		ast.Inspect(af, func(n ast.Node) bool {
			ifStmt, ok := n.(*ast.IfStmt)
			if !ok || !isErrNotNilCond(ifStmt.Cond) || ifStmt.Body == nil {
				return true
			}
			for _, st := range ifStmt.Body.List {
				ret, ok := st.(*ast.ReturnStmt)
				if !ok || len(ret.Results) == 0 {
					continue
				}
				last := ret.Results[len(ret.Results)-1]
				id, ok := last.(*ast.Ident)
				if !ok || id.Name != "err" {
					continue
				}
				line := ctx.FSet.Position(ret.Pos()).Line
				if ctx.IsAllowed(f.Rel, ruleID, line) {
					continue
				}
				out = append(out, checkkit.Finding{
					Rule:    ruleID,
					File:    f.Rel,
					Line:    line,
					Message: "bare `return err` loses operation context; wrap with fmt.Errorf(\"...: %w\", err)",
				})
			}
			return true
		})
	}
	if matched == 0 {
		return nil, fmt.Errorf("%s: %w", ruleID, checkkit.ErrEmptyScope)
	}
	return out, nil
}

func isErrNotNilCond(expr ast.Expr) bool {
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || bin.Op.String() != "!=" {
		return false
	}
	x, xOK := bin.X.(*ast.Ident)
	y, yOK := bin.Y.(*ast.Ident)
	return xOK && yOK && x.Name == "err" && y.Name == "nil"
}
