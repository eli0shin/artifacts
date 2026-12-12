package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"regexp"
	"strings"

	"github.com/XSAM/otelsql"
	"go.opentelemetry.io/otel/attribute"
)

// openTracedSQLite opens the catalog with a client span for every statement,
// carrying the statement text and db.system.name sqlite. OpenObserve's
// Databases view counts only client spans with database attributes, and as it
// cannot parse SQLite's SQL it groups statements by db.operation.name and
// db.collection.name, which are derived from the text.
func openTracedSQLite(dsn string) (*sql.DB, error) {
	return otelsql.Open("sqlite", dsn,
		otelsql.WithAttributes(attribute.String("db.system.name", "sqlite")),
		otelsql.WithAttributesGetter(statementAttributes),
		otelsql.WithSpanNameFormatter(statementSpanName),
		otelsql.WithSpanOptions(otelsql.SpanOptions{
			OmitConnResetSession: true,
			OmitConnectorConnect: true,
			OmitRows:             true,
		}),
	)
}

func statementAttributes(_ context.Context, _ otelsql.Method, query string, _ []driver.NamedValue) []attribute.KeyValue {
	operation, collection := describeStatement(query)
	if operation == "" {
		return nil
	}
	attributes := []attribute.KeyValue{
		attribute.String("db.operation.name", operation),
		attribute.String("db.query.summary", statementSummary(operation, collection)),
	}
	if collection != "" {
		attributes = append(attributes, attribute.String("db.collection.name", collection))
	}
	return attributes
}

// statementSpanName names a statement's span by its db.query.summary, as the
// database span conventions ask; calls without a statement keep otelsql's
// method name, such as sql.conn.begin_tx.
func statementSpanName(_ context.Context, method otelsql.Method, query string) string {
	operation, collection := describeStatement(query)
	if operation == "" {
		return string(method)
	}
	return statementSummary(operation, collection)
}

func statementSummary(operation, collection string) string {
	if collection == "" {
		return operation
	}
	return operation + " " + collection
}

// statementTable finds the first table a statement names: the one it reads
// from, writes into, updates or creates.
var statementTable = regexp.MustCompile(`(?i)\b(?:FROM|INTO|UPDATE|TABLE(?:\s+IF\s+NOT\s+EXISTS)?)\s+([A-Za-z_][A-Za-z0-9_]*)`)

// describeStatement returns a statement's operation, its first keyword, and
// its table. Leading comment lines are skipped: sqlc puts the query's name
// there.
func describeStatement(query string) (operation, collection string) {
	text := strings.TrimSpace(query)
	for strings.HasPrefix(text, "--") {
		end := strings.IndexByte(text, '\n')
		if end < 0 {
			return "", ""
		}
		text = strings.TrimSpace(text[end+1:])
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return "", ""
	}
	operation = strings.ToUpper(words[0])
	if match := statementTable.FindStringSubmatch(text); match != nil {
		collection = match[1]
	}
	return operation, collection
}
