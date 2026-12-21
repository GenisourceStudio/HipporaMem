// Command hippora-inspector is the Hippora memory inspector CLI: browse, view,
// edit, and delete memories (docs PRD §5.8). It reads/writes the same SQLite
// store as the hippora service (run with the service stopped, or use --db).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/config"
	"hippora/internal/domain"
)

func main() {
	configPath := flag.String("config", "", "path to config file")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}

	cfg, _, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ctx := context.Background()
	store, err := sqlite.Open(ctx, cfg.Storage.DBPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()

	memories := app.NewMemoryService(store, app.UUID, nil)

	switch args[0] {
	case "list":
		list(ctx, memories, args[1:])
	case "show":
		show(ctx, memories, args[1:])
	case "edit":
		edit(ctx, memories, args[1:])
	case "rm":
		remove(ctx, memories, args[1:])
	case "entities":
		entities(ctx, memories, args[1:])
	case "entity":
		entity(ctx, memories, store, args[1:])
	default:
		usage()
		os.Exit(2)
	}
}

func list(ctx context.Context, m *app.MemoryService, args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	status := fs.String("status", "", "按状态过滤（active/superseded/pending_review/archived/expired/rejected/deleted）")
	limit := fs.Int("n", 50, "最多显示条数")
	_ = fs.Parse(args)

	var statuses []domain.LifecycleStatus
	if *status != "" {
		statuses = []domain.LifecycleStatus{domain.LifecycleStatus(*status)}
	}

	mems, err := m.List(ctx, statuses, *limit)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(mems) == 0 {
		fmt.Println("(空)")
		return
	}
	for _, mem := range mems {
		fmt.Printf("%s\t%s\t%s\t%s\t%.2f\t%s\n",
			shortID(mem.ID), mem.CognitiveType, mem.ContentCategory, mem.Status, mem.Confidence, truncate(mem.Content, 60))
	}
}

func show(ctx context.Context, m *app.MemoryService, args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: hippora-inspector show <id>")
		os.Exit(2)
	}
	mem, err := m.Get(ctx, domain.ID(args[0]))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("id: %s\n", mem.ID)
	fmt.Printf("type: %s / %s\n", mem.CognitiveType, mem.ContentCategory)
	fmt.Printf("status: %s\n", mem.Status)
	fmt.Printf("confidence: %.2f  importance: %.2f\n", mem.Confidence, mem.Importance)
	fmt.Printf("agent: %s  project: %s\n", mem.AgentID, mem.ProjectID)
	fmt.Printf("version: %d\n", mem.CurrentVersion)
	fmt.Printf("updated: %s\n", mem.UpdatedAt.Format("2006-01-02 15:04"))
	fmt.Printf("content:\n%s\n", mem.Content)
}

func edit(ctx context.Context, m *app.MemoryService, args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: hippora-inspector edit <id> [--content s] [--importance f] [--confidence f] [--status s]")
		os.Exit(2)
	}
	id := args[0]
	fs := flag.NewFlagSet("edit", flag.ExitOnError)
	content := fs.String("content", "", "")
	importance := fs.Float64("importance", -1, "")
	confidence := fs.Float64("confidence", -1, "")
	status := fs.String("status", "", "")
	_ = fs.Parse(args[1:])

	in := app.UpdateInput{}
	if *content != "" {
		in.Content = content
	}
	if *importance >= 0 {
		in.Importance = importance
	}
	if *confidence >= 0 {
		in.Confidence = confidence
	}
	if *status != "" {
		st := domain.LifecycleStatus(*status)
		in.Status = &st
	}

	mem, err := m.Update(ctx, domain.ID(id), in)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%s v%d\n", shortID(mem.ID), mem.CurrentVersion)
}

func remove(ctx context.Context, m *app.MemoryService, args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: hippora-inspector rm <id>")
		os.Exit(2)
	}
	if err := m.Delete(ctx, domain.ID(args[0])); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("deleted")
}

func entities(ctx context.Context, m *app.MemoryService, args []string) {
	fs := flag.NewFlagSet("entities", flag.ExitOnError)
	limit := fs.Int("n", 100, "")
	_ = fs.Parse(args)

	list, err := m.ListEntities(ctx, *limit)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(list) == 0 {
		fmt.Println("(空)")
		return
	}
	for _, e := range list {
		fmt.Printf("%s\t%s\t%s\n", shortID(e.ID), e.EntityType, e.CanonicalName)
	}
}

func entity(ctx context.Context, m *app.MemoryService, store *sqlite.Store, args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: hippora-inspector entity <id>")
		os.Exit(2)
	}
	ent, err := store.Entities().Get(ctx, domain.ID(args[0]))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%s\t%s\n", ent.EntityType, ent.CanonicalName)

	memIDs, err := store.Relations().ListEntityMemories(ctx, ent.ID, 100)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, id := range memIDs {
		mem, err := m.Get(ctx, id)
		if err != nil {
			continue
		}
		fmt.Printf("  %s\t%s\n", shortID(mem.ID), truncate(mem.Content, 60))
	}
}

func shortID(id domain.ID) string {
	s := id.String()
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func usage() {
	fmt.Fprintln(os.Stderr, strings.TrimSpace(`
hippora-inspector <command> [args]

  list [-status s] [-n N]        列出记忆
  show <id>                      查看记忆详情
  edit <id> [--content s] [--importance f] [--confidence f] [--status s]
  rm <id>                        删除记忆
  entities [-n N]                列出实体
  entity <id>                    查看实体关联的记忆`))
}
