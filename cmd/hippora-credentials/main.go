// Command hippora-credentials provisions and rotates local Agent credentials.
// Raw tokens are printed once to stdout and are never written to logs or files.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hippora/internal/core/domain"
	"hippora/internal/httpapi"
)

type scopesFlag []domain.Scope
func (s *scopesFlag) String() string { return fmt.Sprint([]domain.Scope(*s)) }
func (s *scopesFlag) Set(value string) error {
	scope, err := parseScope(value)
	if err != nil { return err }
	*s = append(*s, scope)
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "hippora-credentials:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr *os.File) error {
	if len(args) == 0 { return usage(stderr) }
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("create", flag.ContinueOnError); fs.SetOutput(stderr)
		path := fs.String("registry", defaultRegistryPath(), "credential registry path")
		subject := fs.String("subject", "", "stable Agent subject")
		var read, write scopesFlag
		fs.Var(&read, "read-scope", "read grant: personal, project:<id>, or agent_private:<id> (repeatable)")
		fs.Var(&write, "write-scope", "write grant: personal, project:<id>, or agent_private:<id> (repeatable)")
		if err := fs.Parse(args[1:]); err != nil { return err }
		if fs.NArg() != 0 { return fmt.Errorf("unexpected positional arguments") }
		token, err := httpapi.ProvisionCredential(*path, *subject, read, write)
		if err != nil { return err }
		fmt.Fprintln(stdout, token)
		return nil
	case "rotate":
		fs := flag.NewFlagSet("rotate", flag.ContinueOnError); fs.SetOutput(stderr)
		path := fs.String("registry", defaultRegistryPath(), "credential registry path")
		subject := fs.String("subject", "", "stable Agent subject")
		if err := fs.Parse(args[1:]); err != nil { return err }
		if fs.NArg() != 0 || strings.TrimSpace(*subject) == "" { return fmt.Errorf("rotate requires --subject") }
		token, err := httpapi.RotateCredential(*path, *subject)
		if err != nil { return err }
		fmt.Fprintln(stdout, token)
		return nil
	case "revoke":
		fs := flag.NewFlagSet("revoke", flag.ContinueOnError); fs.SetOutput(stderr)
		path := fs.String("registry", defaultRegistryPath(), "credential registry path")
		subject := fs.String("subject", "", "stable Agent subject")
		if err := fs.Parse(args[1:]); err != nil { return err }
		if fs.NArg() != 0 || strings.TrimSpace(*subject) == "" { return fmt.Errorf("revoke requires --subject") }
		return httpapi.RevokeCredential(*path, *subject)
	default:
		return usage(stderr)
	}
}

func parseScope(value string) (domain.Scope, error) {
	parts := strings.SplitN(strings.TrimSpace(value), ":", 2)
	switch parts[0] {
	case "personal":
		if len(parts) != 1 { return domain.Scope{}, fmt.Errorf("personal scope does not accept an ID") }
		return domain.Scope{Type: domain.ScopePersonal}, nil
	case "project", "agent_private":
		if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" { return domain.Scope{}, fmt.Errorf("%s scope requires :<id>", parts[0]) }
		kind := domain.ScopeProject
		if parts[0] == "agent_private" { kind = domain.ScopeAgentPrivate }
		return domain.Scope{Type: kind, ID: parts[1]}, nil
	default:
		return domain.Scope{}, fmt.Errorf("unsupported scope %q", value)
	}
}

func defaultRegistryPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" { return filepath.Join(".hippora", "agents.json") }
	return filepath.Join(home, ".hippora", "agents.json")
}

func usage(stderr *os.File) error {
	fmt.Fprintln(stderr, "usage: hippora-credentials <create|rotate|revoke> [flags]")
	fmt.Fprintln(stderr, "create: --subject ID --read-scope SCOPE [--write-scope SCOPE] [--registry PATH]")
	fmt.Fprintln(stderr, "rotate/revoke: --subject ID [--registry PATH]")
	return fmt.Errorf("invalid command")
}
