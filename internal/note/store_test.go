package note

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func setupStore(t *testing.T) *Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return NewStore(database)
}

func seedNote(t *testing.T, store *Store, dir string, idx int, title string) *Note {
	t.Helper()
	n := &Note{
		ID:        fmt.Sprintf("note_%02d", idx),
		Directory: dir,
		Title:     title,
		Query:     fmt.Sprintf("query %02d", idx),
		Content:   fmt.Sprintf("content %02d", idx),
		Status:    StatusDone,
		Source:    SourceManual,
		CreatedAt: int64(idx),
		UpdatedAt: int64(idx),
	}
	if err := store.Create(n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestListPageReturnsRequestedPageAndTotal(t *testing.T) {
	store := setupStore(t)
	dir := t.TempDir()
	for i := 1; i <= 7; i++ {
		seedNote(t, store, dir, i, fmt.Sprintf("Note %02d", i))
	}

	page, err := store.ListPage(dir, "", 2, 3)
	if err != nil {
		t.Fatal(err)
	}

	if page.Total != 7 || page.Page != 2 || page.PageSize != 3 {
		t.Fatalf("page metadata = %+v, want total=7 page=2 pageSize=3", page)
	}
	got := []string{}
	for _, n := range page.Items {
		got = append(got, n.ID)
	}
	want := []string{"note_04", "note_03", "note_02"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("items = %v, want %v", got, want)
		}
	}
}

func TestListPageFiltersByQuery(t *testing.T) {
	store := setupStore(t)
	dir := t.TempDir()
	seedNote(t, store, dir, 1, "Alpha Guide")
	seedNote(t, store, dir, 2, "Beta Notes")
	seedNote(t, store, dir, 3, "Alpha Reference")

	page, err := store.ListPage(dir, "alpha", 1, 10)
	if err != nil {
		t.Fatal(err)
	}

	if page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("page = %+v, want 2 matching notes", page)
	}
	for _, n := range page.Items {
		if n.Title == "Beta Notes" {
			t.Fatalf("unexpected non-matching note: %+v", n)
		}
	}
}
