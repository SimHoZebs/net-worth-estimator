package sqlite

import (
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestDerivedSchemaMatchesFreshDatabase asserts the validation lists derived
// from the setup DDL equal the objects in a fresh database, so a schema edit
// in one place cannot leave validation behind.
func TestDerivedSchemaMatchesFreshDatabase(t *testing.T) {
	d, err := SetupDatabase(filepath.Join(t.TempDir(), "derived.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	readColumns := map[string]string{}
	rows, err := d.SQL().Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	for _, table := range tables {
		quoted := `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
		columnRows, err := d.SQL().Query(`SELECT name FROM pragma_table_info(` + quoted + `) ORDER BY cid`)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for columnRows.Next() {
			var name string
			if err := columnRows.Scan(&name); err != nil {
				columnRows.Close()
				t.Fatal(err)
			}
			names = append(names, name)
		}
		if err := columnRows.Err(); err != nil {
			columnRows.Close()
			t.Fatal(err)
		}
		columnRows.Close()
		readColumns[table] = strings.Join(names, ", ")
	}
	if !reflect.DeepEqual(readColumns, requiredSchemaColumns) {
		t.Fatalf("derived columns differ from fresh database")
	}
	readIndexes := map[string]string{}
	indexRows, err := d.SQL().Query(`SELECT name, tbl_name FROM sqlite_master WHERE type = 'index' AND name NOT LIKE 'sqlite_autoindex%'`)
	if err != nil {
		t.Fatal(err)
	}
	for indexRows.Next() {
		var name, table string
		if err := indexRows.Scan(&name, &table); err != nil {
			indexRows.Close()
			t.Fatal(err)
		}
		readIndexes[name] = table
	}
	if err := indexRows.Err(); err != nil {
		indexRows.Close()
		t.Fatal(err)
	}
	indexRows.Close()
	if !reflect.DeepEqual(readIndexes, requiredSchemaIndexes) {
		t.Fatalf("derived indexes differ from fresh database")
	}
	readTriggers := map[string]string{}
	triggerRows, err := d.SQL().Query(`SELECT name, tbl_name FROM sqlite_master WHERE type = 'trigger'`)
	if err != nil {
		t.Fatal(err)
	}
	for triggerRows.Next() {
		var name, table string
		if err := triggerRows.Scan(&name, &table); err != nil {
			triggerRows.Close()
			t.Fatal(err)
		}
		readTriggers[name] = table
	}
	if err := triggerRows.Err(); err != nil {
		triggerRows.Close()
		t.Fatal(err)
	}
	triggerRows.Close()
	if !reflect.DeepEqual(readTriggers, requiredSchemaTriggers) {
		t.Fatalf("derived triggers differ from fresh database")
	}
	var want []string
	for table := range requiredSchemaColumns {
		want = append(want, table)
	}
	sort.Strings(want)
	if !reflect.DeepEqual(want, expectedSchemaTables()) {
		t.Fatalf("expected tables differ from derived columns")
	}
}
