package semantic

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

// A small workspace with a login area, something that calls into it, and an
// unrelated area that must not be pulled in.
var moduleFixture = map[string]string{
	"auth/login.go": `package auth

// LoginRequest carries login credentials.
type LoginRequest struct{ User string }

// Login authenticates a user and starts a session.
func Login(req LoginRequest) bool {
	return validateLogin(req) && startSession(req.User)
}

func validateLogin(req LoginRequest) bool { return req.User != "" }
`,
	"auth/session.go": `package auth

// startSession records a login session.
func startSession(user string) bool { return user != "" }

// Logout ends a login session.
func Logout(user string) bool { return user != "" }
`,
	"api/handler.go": `package api

import "example.com/proj/auth"

// HandleLogin is the HTTP entry point for logging in.
func HandleLogin(user string) bool {
	return auth.Login(auth.LoginRequest{User: user})
}
`,
	"billing/invoice.go": `package billing

// ComputeInvoice totals a customer invoice.
func ComputeInvoice(cents int) int { return cents * 2 }

func roundCents(v int) int { return v }
`,
}

func newModuleFixtureEngine(t *testing.T) (string, *Service) {
	t.Helper()
	dir := t.TempDir()
	for rel, src := range moduleFixture {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dbPath := filepath.Join(dir, ".minicode", "test.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	svc := NewService(database)
	if _, err := svc.Build(context.Background(), dir, true); err != nil {
		t.Fatal(err)
	}
	return dir, svc
}

func TestModule_GroupsLoginFiles(t *testing.T) {
	dir, svc := newModuleFixtureEngine(t)

	res, err := svc.Module(context.Background(), dir, "login", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Seeds) == 0 {
		t.Fatal("expected the query to match some symbols")
	}

	scores := map[string]int{}
	for _, f := range res.Files {
		scores[f.FilePath] = f.Score
		t.Logf("  %-24s score=%-4d matched=%v callsInto=%v calledBy=%v sameDir=%v imports=%v",
			f.FilePath, f.Score, f.Evidence.Matched, f.Evidence.CallsInto,
			f.Evidence.CalledBy, f.Evidence.SameDir, f.Evidence.ImportsModule)
	}

	// The file defining Login must be present and rank above everything else.
	loginScore, ok := scores["auth/login.go"]
	if !ok {
		t.Fatalf("auth/login.go missing from module result: %v", scores)
	}
	for path, score := range scores {
		if path != "auth/login.go" && score > loginScore {
			t.Errorf("%s (%d) outranked auth/login.go (%d)", path, score, loginScore)
		}
	}

	// The HTTP entry point calls into the module, so it belongs to the answer.
	if _, ok := scores["api/handler.go"]; !ok {
		t.Errorf("api/handler.go calls auth.Login but was not attributed to the module")
	}

	// The unrelated area must not outrank a real member.
	if billing, ok := scores["billing/invoice.go"]; ok && billing >= loginScore {
		t.Errorf("unrelated billing/invoice.go scored %d vs login %d", billing, loginScore)
	}
}

// Every returned file must carry evidence, since the whole point is that the
// answer can be judged rather than taken on faith.
func TestModule_EveryFileHasEvidence(t *testing.T) {
	dir, svc := newModuleFixtureEngine(t)
	res, err := svc.Module(context.Background(), dir, "login", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range res.Files {
		e := f.Evidence
		if len(e.Matched) == 0 && len(e.CallsInto) == 0 && len(e.CalledBy) == 0 && !e.SameDir && !e.ImportsModule {
			t.Errorf("%s was included with no evidence", f.FilePath)
		}
		if f.Score <= 0 {
			t.Errorf("%s has non-positive score %d", f.FilePath, f.Score)
		}
	}
}

func TestModule_EmptyAndUnknownQueries(t *testing.T) {
	dir, svc := newModuleFixtureEngine(t)

	if _, err := svc.Module(context.Background(), dir, "   ", 10); err == nil {
		t.Error("expected an error for a blank query")
	}

	res, err := svc.Module(context.Background(), dir, "zzzznotpresent", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 0 {
		var got []string
		for _, f := range res.Files {
			got = append(got, f.FilePath)
		}
		t.Errorf("unknown query returned files: %s", strings.Join(got, ", "))
	}
}

// Ranking must not depend on map iteration order.
func TestModule_Deterministic(t *testing.T) {
	dir, svc := newModuleFixtureEngine(t)
	var first []string
	for i := 0; i < 10; i++ {
		res, err := svc.Module(context.Background(), dir, "login", 20)
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		for _, f := range res.Files {
			order = append(order, f.FilePath)
		}
		if i == 0 {
			first = order
			continue
		}
		if strings.Join(order, "|") != strings.Join(first, "|") {
			t.Fatalf("run %d order %v differs from %v", i, order, first)
		}
	}
}
