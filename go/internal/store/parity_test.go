package store

import (
	"database/sql"
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func dumpSchema(t *testing.T, db *sql.DB) map[string]any {
	t.Helper()
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		t.Fatalf("tables: %v", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table: %v", err)
		}
		tables = append(tables, name)
	}
	rows.Close()

	result := map[string]any{"tables": map[string]any{}}
	for _, table := range tables {
		columnRows, err := db.Query("PRAGMA table_info(" + table + ")")
		if err != nil {
			t.Fatalf("table_info %s: %v", table, err)
		}
		columns := []any{}
		for columnRows.Next() {
			var cid, notNull, primaryKey int
			var name, columnType string
			var defaultValue any
			if err := columnRows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
				t.Fatalf("scan column: %v", err)
			}
			columns = append(columns, map[string]any{
				"name": name, "type": columnType, "notnull": notNull,
				"default": defaultValue, "pk": primaryKey,
			})
		}
		columnRows.Close()

		indexRows, err := db.Query("PRAGMA index_list(" + table + ")")
		if err != nil {
			t.Fatalf("index_list %s: %v", table, err)
		}
		indexes := []any{}
		type indexEntry struct {
			name, origin    string
			unique, partial int
		}
		var entries []indexEntry
		for indexRows.Next() {
			var seq int
			var entry indexEntry
			if err := indexRows.Scan(&seq, &entry.name, &entry.unique, &entry.origin, &entry.partial); err != nil {
				t.Fatalf("scan index: %v", err)
			}
			entries = append(entries, entry)
		}
		indexRows.Close()
		sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
		for _, entry := range entries {
			infoRows, err := db.Query("PRAGMA index_info(" + entry.name + ")")
			if err != nil {
				t.Fatalf("index_info %s: %v", entry.name, err)
			}
			fields := []any{}
			for infoRows.Next() {
				var seqno, cid int
				var name sql.NullString
				if err := infoRows.Scan(&seqno, &cid, &name); err != nil {
					t.Fatalf("scan index field: %v", err)
				}
				fields = append(fields, name.String)
			}
			infoRows.Close()
			indexes = append(indexes, map[string]any{
				"name": entry.name, "unique": entry.unique, "origin": entry.origin,
				"partial": entry.partial, "columns": fields,
			})
		}

		fkRows, err := db.Query("PRAGMA foreign_key_list(" + table + ")")
		if err != nil {
			t.Fatalf("foreign_key_list %s: %v", table, err)
		}
		foreignKeys := []any{}
		for fkRows.Next() {
			var id, seq int
			var target, from, onUpdate, onDelete string
			var to, match sql.NullString
			if err := fkRows.Scan(&id, &seq, &target, &from, &to, &onUpdate, &onDelete, &match); err != nil {
				t.Fatalf("scan fk: %v", err)
			}
			foreignKeys = append(foreignKeys, map[string]any{
				"table": target, "from": from, "to": to.String,
				"on_update": onUpdate, "on_delete": onDelete, "match": match.String,
			})
		}
		fkRows.Close()

		result["tables"].(map[string]any)[table] = map[string]any{
			"columns": columns, "indexes": indexes, "foreign_keys": foreignKeys,
		}
	}

	triggerRows, err := db.Query("SELECT name, tbl_name, sql FROM sqlite_master WHERE type='trigger' ORDER BY name")
	if err != nil {
		t.Fatalf("triggers: %v", err)
	}
	triggers := []any{}
	for triggerRows.Next() {
		var name, table string
		var text sql.NullString
		if err := triggerRows.Scan(&name, &table, &text); err != nil {
			t.Fatalf("scan trigger: %v", err)
		}
		triggers = append(triggers, map[string]any{
			"name": name, "table": table, "sql": strings.Join(strings.Fields(text.String), " "),
		})
	}
	triggerRows.Close()
	result["triggers"] = triggers

	versions := []any{}
	versionRows, err := db.Query("SELECT version FROM schema_versions ORDER BY id")
	if err == nil {
		for versionRows.Next() {
			var version int
			if err := versionRows.Scan(&version); err != nil {
				t.Fatalf("scan version: %v", err)
			}
			versions = append(versions, version)
		}
		versionRows.Close()
	}
	result["schema_versions"] = versions
	return result
}

func TestStorageSchemaParity(t *testing.T) {
	raw, err := os.ReadFile("../../../parity/fixtures/storage.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var expected map[string]any
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}

	dir := t.TempDir()
	memory, err := OpenMemory(dir + "/memory.db")
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	defer memory.Close()
	catalog, err := OpenCatalog(dir + "/rag_catalog.db")
	if err != nil {
		t.Fatalf("open catalog: %v", err)
	}
	defer catalog.Close()

	memoryActual := normalizeSchema(t, dumpSchema(t, memory.DB))
	catalogActual := normalizeSchema(t, dumpSchema(t, catalog.DB))
	if !reflect.DeepEqual(memoryActual, expected["memory"]) {
		diffSchema(t, "memory", memoryActual, expected["memory"])
	}
	if !reflect.DeepEqual(catalogActual, expected["catalog"]) {
		diffSchema(t, "catalog", catalogActual, expected["catalog"])
	}
}

func normalizeSchema(t *testing.T, value any) any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	return normalized
}

func diffSchema(t *testing.T, name string, got, want any) {
	t.Helper()
	gotJSON, _ := json.MarshalIndent(got, "", "  ")
	wantJSON, _ := json.MarshalIndent(want, "", "  ")
	t.Fatalf("%s schema mismatch:\n got %s\nwant %s", name, gotJSON, wantJSON)
}
