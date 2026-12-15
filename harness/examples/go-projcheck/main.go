// Command projcheck is a minimal single-entry AST guardrail CLI.
// Exit codes: 0 = pass, 1 = rule violation or stale allow/baseline, 2 = tool/scope error.
package main

import (
	"flag"
	"fmt"
	"os"

	"example.com/go-projcheck/internal/checkkit"
	"example.com/go-projcheck/internal/rules"
)

func main() {
	root := flag.String("root", ".", "repository root to scan")
	onlyRule := flag.String("rule", "", "run a single rule ID")
	list := flag.Bool("list", false, "list registered rules and exit")
	flag.Parse()

	all := rules.All()
	if *list {
		for _, r := range all {
			fmt.Printf("%-36s %s\n", r.ID, r.Description)
		}
		return
	}

	ctx, err := checkkit.Load(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "projcheck error: %v\n", err)
		os.Exit(2)
	}

	executed := make(map[string]bool)
	var findings []checkkit.Finding
	for _, r := range all {
		if *onlyRule != "" && r.ID != *onlyRule {
			continue
		}
		executed[r.ID] = true
		got, err := r.Run(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "projcheck tool error (%s): %v\n", r.ID, err)
			os.Exit(2)
		}
		findings = append(findings, got...)
	}
	findings = append(findings, ctx.UnusedAllows(executed)...)

	for _, f := range findings {
		fmt.Println(f.String())
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}
