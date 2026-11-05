package history

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// BenchmarkLoad3000Moves walks a repo of 50 tickets and 3000 commits, each a
// move of one ticket, as a busy team's tickets repo would have after a while.
//
//	./test.sh -run '^$' -bench Load ./internal/history
func BenchmarkLoad3000Moves(b *testing.B) {
	testrepo.IsolateGit(b)
	dir := b.TempDir()
	testrepo.Git(b, dir, "init", "-q", "-b", "main")

	// git fast-import builds the commits in one go.
	const tickets, commits = 50, 3000
	statuses := []string{"todo", "in-progress", "review", "done"}
	var s strings.Builder
	file := func(n, step int) string {
		return ticket(fmt.Sprintf("SPD-%d", n), statuses[step%len(statuses)], fmt.Sprint(1+step/40)).Render()
	}
	data := func(content string) { fmt.Fprintf(&s, "data %d\n%s\n", len(content), content) }
	for c := 0; c < commits; c++ {
		fmt.Fprintf(&s, "commit refs/heads/main\ncommitter Bench <bench@example.com> %d +0000\n", 1793800000+c*60)
		data(fmt.Sprintf("move %d", c)) // each commit follows on from the one before
		if c == 0 {
			for n := 1; n <= tickets; n++ {
				fmt.Fprintf(&s, "M 100644 inline tickets/SPD-%d.md\n", n)
				data(file(n, 0))
			}
		} else {
			n := 1 + c%tickets
			fmt.Fprintf(&s, "M 100644 inline tickets/SPD-%d.md\n", n)
			data(file(n, c/tickets+1))
		}
	}
	cmd := exec.Command("git", "-C", dir, "fast-import", "--quiet")
	cmd.Stdin = strings.NewReader(s.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("fast-import: %v: %s", err, out)
	}
	testrepo.Git(b, dir, "checkout", "-q", "main")
	head := testrepo.Git(b, dir, "rev-parse", "HEAD")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h, err := Load(dir, "tickets", head, spdID)
		if err != nil {
			b.Fatal(err)
		}
		if len(h.Tickets) != tickets {
			b.Fatalf("%d tickets, want %d", len(h.Tickets), tickets)
		}
	}
}
