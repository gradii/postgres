package postgres

import (
	"github.com/gradii/framework/contracts/database/driver"
	"github.com/gradii/framework/database/schema"
	"github.com/gradii/framework/errors"
	"github.com/stretchr/testify/require"
	"io"
	"strings"
	"testing"
)

func TestSchemaMixedColumns(t *testing.T) {
	g := NewSchemaGrammar("pre_")
	g.SetVersionResolver(func() (string, error) { return "18.0", nil })
	blueprint := schema.NewBlueprint(nil, "pre_", "items")
	blueprint.Create()
	blueprint.BigIncrements("id")
	blueprint.String("name", 80).Collation("C")
	blueprint.Binary("payload")
	blueprint.IpAddress("ip")
	blueprint.MacAddress("mac")
	blueprint.Integer("size").StoredAs("char_length(name)")
	blueprint.Integer("virtual_size").VirtualAs("char_length(name)")
	statements, err := blueprint.CompileStatements(g)
	require.NoError(t, err)
	sql := statements[0].SQL
	for _, fragment := range []string{`create table "pre_items"`, `"id" bigserial`, `"name" varchar(80) collate "C"`, `"payload" bytea`, `"ip" inet`, `"mac" macaddr`, `generated always as (char_length(name)) stored`, `generated always as (char_length(name)) virtual`} {
		require.Contains(t, sql, fragment)
	}
}
func TestSchemaGeneratedVersionBoundaries(t *testing.T) {
	for _, test := range []struct {
		version string
		stored  bool
		valid   bool
	}{{"11.22", true, false}, {"12.0", true, true}, {"17.5", false, false}, {"18.0", false, true}} {
		g := NewSchemaGrammar("")
		g.SetVersionResolver(func() (string, error) { return test.version, nil })
		blueprint := schema.NewBlueprint(nil, "", "items")
		blueprint.Create()
		column := blueprint.Integer("n")
		if test.stored {
			column.StoredAs("1")
		} else {
			column.VirtualAs("1")
		}
		_, err := blueprint.CompileStatements(g)
		if test.valid {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, errors.SchemaFeatureNotSupported)
		}
	}
}
func TestSchemaMetadataVersionAndBindings(t *testing.T) {
	g := NewSchemaGrammar("")
	for _, version := range []string{"9.6.24", "11.22", "12.0", "18.0"} {
		g.SetVersionResolver(func() (string, error) { return version, nil })
		statement, err := g.CompileSchemaMetadata(driver.SchemaMetadataQuery{Kind: "columns", Schema: "odd'schema", Table: "items"})
		require.NoError(t, err)
		require.Equal(t, []any{"items", "odd'schema"}, statement.Bindings)
		require.NotContains(t, statement.SQL, "odd'schema")
		require.Equal(t, serverMajor(version) >= 12, strings.Contains(statement.SQL, "a.attgenerated"))
		require.Equal(t, serverMajor(version) >= 10, strings.Contains(statement.SQL, "a.attidentity"))
	}
	g.SetVersionResolver(func() (string, error) { return "", io.ErrUnexpectedEOF })
	_, err := g.CompileSchemaMetadata(driver.SchemaMetadataQuery{Kind: "columns"})
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
}
func TestSchemaSearchPathAndOperations(t *testing.T) {
	g := NewSchemaGrammar("")
	catalog := &currentSchemaCatalog{rows: []map[string]any{{"name": "app"}, {"name": "public"}}}
	names, err := g.ResolveCurrentSchemas(driver.SchemaConnectionInfo{Username: "app", SearchPath: `"$user", public`}, catalog)
	require.NoError(t, err)
	require.Equal(t, []string{"app", "public"}, names)
	require.Equal(t, "select unnest(current_schemas(false)) as name", catalog.statement.SQL)
	statements, err := g.CompileSchemaOperation(driver.SchemaOperation{Kind: "dropAllTypes", Types: []driver.Type{{Name: "enum_name", Schema: "tenant", Type: "enum"}, {Name: "domain_name", Schema: "tenant", Type: "domain"}, {Name: "_array", Schema: "tenant", Implicit: true}}})
	require.NoError(t, err)
	require.Equal(t, []driver.SchemaStatement{{SQL: `drop type "tenant"."enum_name" cascade`}, {SQL: `drop domain "tenant"."domain_name" cascade`}}, statements)
	require.True(t, g.SchemaExecutionPolicy(nil).Transactional)
	require.True(t, g.SchemaOperationPolicy(driver.SchemaOperation{Kind: "dropAllTables"}).Transactional)
	require.False(t, g.SchemaOperationPolicy(driver.SchemaOperation{Kind: "createDatabase"}).Transactional)
}

func TestSchemaIdentityChangeStartingValuesDateYearAndMetadataNamespace(t *testing.T) {
	g := NewSchemaGrammar("app_")
	createBp := schema.NewBlueprint(nil, "app_", "public.very_long_table_name_for_serial_sequence_lookup")
	createBp.Create()
	createBp.BigIncrements("id").StartingValue(500)
	createBp.Date("event_date").UseCurrent()
	createBp.Year("event_year").UseCurrent()
	statements, err := createBp.CompileStatements(g)
	require.NoError(t, err)
	require.Equal(t, []driver.SchemaStatement{
		{SQL: `create table "public"."app_very_long_table_name_for_serial_sequence_lookup" ("id" bigserial not null primary key, "event_date" date not null default CURRENT_DATE, "event_year" integer not null default EXTRACT(YEAR FROM CURRENT_DATE))`},
		{SQL: `select setval(pg_get_serial_sequence('"public"."app_very_long_table_name_for_serial_sequence_lookup"', 'id'), 500, false)`},
	}, statements)

	alterBp := schema.NewBlueprint(nil, "", "users")
	alterBp.Increments("id").GeneratedAs("start with 10").Always().Change()
	alterBp.BigInteger("plain_id").Change()
	alterBp.Increments("serial_id").Change()
	alterBp.Date("d").UseCurrent().Change()
	alterBp.Year("y").UseCurrent().Change()
	statements, err = alterBp.CompileStatements(NewSchemaGrammar(""))
	require.NoError(t, err)
	require.Equal(t, `alter table "users" alter column "id" type integer, alter column "id" set not null, alter column "id" drop identity if exists, alter column "id" add generated always as identity (start with 10)`, statements[0].SQL)
	require.Equal(t, `alter table "users" alter column "plain_id" type bigint, alter column "plain_id" set not null, alter column "plain_id" drop default, alter column "plain_id" drop identity if exists`, statements[1].SQL)
	require.Equal(t, `alter table "users" alter column "serial_id" type integer, alter column "serial_id" set not null`, statements[2].SQL)
	require.Contains(t, statements[3].SQL, `alter column "d" set default CURRENT_DATE`)
	require.Contains(t, statements[4].SQL, `alter column "y" set default EXTRACT(YEAR FROM CURRENT_DATE)`)

	metaGrammar := NewSchemaGrammar("")
	metaGrammar.SetVersionResolver(func() (string, error) { return "16.0", nil })
	for _, test := range []struct {
		raw, want string
	}{
		{`"tenant"`, "tenant"},
		{"$user", ""},
		{`"$user"`, ""},
		{`"$user", public`, ""},
		{"app,public", ""},
	} {
		for _, kind := range []string{"hasTable", "columns", "indexes", "foreignKeys"} {
			stmt, err := metaGrammar.CompileSchemaMetadata(driver.SchemaMetadataQuery{Kind: kind, Schema: test.raw, Table: "items"})
			require.NoError(t, err)
			require.Equal(t, []any{"items", test.want}, stmt.Bindings)
		}
	}
}
