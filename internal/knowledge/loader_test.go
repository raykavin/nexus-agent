package knowledge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	rmodels "github.com/raykavin/gorag/pkg/models"
)

func TestReadKnowledgeRolePropagationAndDefault(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("role-propagation"), 0o600); err != nil {
		t.Fatal(err)
	}

	data := []rmodels.KnowledgeChunk{
		{
			ID:      "S1",
			Content: "system-inline",
			Role:    "system",
			Files:   []string{"note.txt"},
		},
		{
			ID:      "U1",
			Content: "user-inline",
		},
	}

	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "knowledge.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	chunks, err := ReadKnowledge(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) < 3 {
		t.Fatalf("expected expanded chunks, got %d", len(chunks))
	}

	seenDefaultUser := false
	for _, c := range chunks {
		if strings.HasPrefix(c.ID, "S1") && c.Role != "system" {
			t.Fatalf("expected system role for S1 chunks, got %q (chunk=%+v)", c.Role, c)
		}
		if strings.HasPrefix(c.ID, "U1") {
			seenDefaultUser = true
			if c.Role != "user" {
				t.Fatalf("expected default user role for U1 chunks, got %q", c.Role)
			}
		}
	}

	if !seenDefaultUser {
		t.Fatal("expected user chunk with default role")
	}
}
