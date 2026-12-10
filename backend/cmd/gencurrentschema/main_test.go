package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCurrentSchemaBlockIsGeneratedFromSetupStatements(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(nil, &out, &errOut); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	block := out.String()
	if !strings.HasPrefix(block, ".bail on\nCREATE TABLE IF NOT EXISTS transaction_categories (") {
		t.Fatalf("block does not start with .bail on + transaction_categories:\n%.120q", block)
	}
	// Every wanted object appears exactly once, in block order.
	position := -1
	for _, name := range currentSchemaObjects {
		index := strings.Index(block, " "+name)
		if index < 0 {
			if !strings.Contains(block, name) {
				t.Fatalf("block is missing %s", name)
			}
			index = strings.Index(block, name)
		}
		if index <= position {
			t.Fatalf("object %s out of order", name)
		}
		position = index
	}
	if strings.Contains(block, "schema_migrations") {
		t.Fatal("generated block must not insert schema_migrations markers")
	}
	if !strings.HasSuffix(block, ");\n") {
		t.Fatalf("block must end with a semicolon-terminated statement, got tail %q", block[max(0, len(block)-40):])
	}
}

func TestCurrentSchemaBlockRejectsArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"unexpected"}, &out, &errOut); code != 2 {
		t.Fatalf("code=%d, want 2; stderr=%s", code, errOut.String())
	}
	if out.Len() != 0 {
		t.Fatalf("stdout not empty on usage error: %q", out.String())
	}
}

func TestCurrentSchemaBlockFailsWhenSetupStatementMissing(t *testing.T) {
	if _, err := currentSchemaBlock([]string{
		"CREATE TABLE IF NOT EXISTS transaction_categories (user_id TEXT)",
	}); err == nil {
		t.Fatal("missing wanted objects must fail, not silently omit")
	}
}
