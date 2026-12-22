package content

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAddCommentsToWorkItems(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	if err := InitProject(root, "project", "Project"); err != nil {
		t.Fatal(err)
	}
	owners := []string{"project"}
	parent := "project"
	for _, kind := range []string{"epic", "feature", "list", "task", "task"} {
		id, err := CreateItem(root, parent, NewItem{Type: kind, Title: kind})
		if err != nil {
			t.Fatal(err)
		}
		owners = append(owners, id)
		parent = id
	}
	for _, input := range []NewItem{
		{Type: "milestone", Title: "Release", Due: "2028-03-01"},
		{Type: "event", Title: "Meeting", Start: "2028-03-01T10:00:00Z", End: "2028-03-01T11:00:00Z"},
	} {
		id, err := CreateItem(root, "project", input)
		if err != nil {
			t.Fatal(err)
		}
		owners = append(owners, id)
	}
	for _, ownerID := range owners {
		project, err := LoadProject(root)
		if err != nil {
			t.Fatal(err)
		}
		owner := findByID(&project, ownerID)
		path := filepath.Join(owner.Directory, kinds[owner.Type].document)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		body := "  # Note\r\n<script>untrusted</script>\n"
		earliest := time.Now().UTC().Truncate(time.Second)
		id, err := AddComment(root, ownerID, "preview", body)
		if err != nil {
			t.Fatalf("add comment to %s: %v", owner.Type, err)
		}
		loaded, err := LoadProject(root)
		if err != nil {
			t.Fatal(err)
		}
		comment := findByID(&loaded, id)
		if comment == nil || comment.Type != "comment" || comment.Author != "preview" || comment.Description != "\n"+body ||
			comment.Directory != filepath.Join(owner.Directory, "comments", id) {
			t.Fatalf("incorrect comment: %+v", comment)
		}
		created, err := time.Parse(time.RFC3339, comment.Created)
		if err != nil || created.Before(earliest) || created.After(time.Now()) {
			t.Fatalf("incorrect comment timestamp: %q, %v", comment.Created, err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("owner changed: %v", err)
		}
		if _, err := AddComment(root, id, "preview", "Reply"); !errors.Is(err, ErrItemNotFound) {
			t.Fatalf("comment accepted a nested comment: %v", err)
		}
	}
}

func TestAddCommentRejectsInvalidInput(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	attachment, err := AddAttachment(root, "project", "file.txt", strings.NewReader("data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, owner, author, body string
		want                      error
	}{
		{"missing owner", "missing", "preview", "Text", ErrItemNotFound},
		{"attachment owner", attachment, "preview", "Text", ErrItemNotFound},
		{"empty author", "project", "", "Text", ErrInvalidItem},
		{"invalid author", "project", "../user", "Text", ErrInvalidItem},
		{"blank body", "project", "preview", " \t\r\n", ErrInvalidItem},
		{"invalid UTF-8", "project", "preview", string([]byte{0xff}), ErrInvalidItem},
		{"oversize body", "project", "preview", strings.Repeat("x", MaxDescriptionBytes+1), ErrInvalidItem},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := AddComment(root, tc.owner, tc.author, tc.body); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			project, err := LoadProject(root)
			if err != nil || len(project.Children) != 1 || project.Children[0].ID != attachment {
				t.Fatalf("failed comment changed project: %+v, %v", project, err)
			}
		})
	}
	if _, err := AddComment(root, "project", "preview", strings.Repeat("x", MaxDescriptionBytes)); err != nil {
		t.Fatalf("maximum-sized comment rejected: %v", err)
	}
}
