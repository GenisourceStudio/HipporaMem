// Command hippora-review is the approval CLI for Background Worker proposals:
//
//	hippora-review -db <path> -list                  # list proposed proposals
//	hippora-review -db <path> -approve <id> [-note]  # approve (proposed -> approved)
//	hippora-review -db <path> -reject  <id> [-note]  # reject  (proposed -> rejected)
//	hippora-review -db <path> -show    <id>          # show one proposal
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitedreaming"
	"hippora/internal/extensions/dreaming"
)

func main() {
	db := flag.String("db", "", "Core database path")
	list := flag.Bool("list", false, "list proposed proposals")
	approve := flag.String("approve", "", "approve a proposal by id")
	reject := flag.String("reject", "", "reject a proposal by id")
	show := flag.String("show", "", "show one proposal")
	note := flag.String("note", "", "optional reviewer note")
	flag.Parse()
	if *db == "" {
		fmt.Fprintln(os.Stderr, "hippora-review: -db is required")
		os.Exit(2)
	}
	ctx := context.Background()
	core, err := sqlitecore.Open(ctx, *db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer core.Close()
	store := sqlitedreaming.Open(core.SQLHandle())

	switch {
	case *list:
		ps, err := store.List(ctx, dreaming.StatusProposed)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, p := range ps {
			fmt.Printf("%s  %s  %v  %s\n", p.ID, p.Kind, p.TargetIDs, p.Rationale)
		}
		fmt.Printf("%d proposed proposals\n", len(ps))
	case *approve != "":
		if err := store.Transition(ctx, *approve, dreaming.StatusApproved, "hippora-review", *note); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("approved", *approve)
	case *reject != "":
		if err := store.Transition(ctx, *reject, dreaming.StatusRejected, "hippora-review", *note); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("rejected", *reject)
	case *show != "":
		p, ok, err := store.Get(ctx, *show)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if !ok {
			fmt.Fprintln(os.Stderr, "not found")
			os.Exit(1)
		}
		fmt.Printf("%s scope=%s kind=%s targets=%v status=%s rationale=%s\n", p.ID, p.ScopeID, p.Kind, p.TargetIDs, p.Status, p.Rationale)
	default:
		flag.PrintDefaults()
	}
}
