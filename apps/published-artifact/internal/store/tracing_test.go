package store_test

import (
	"path/filepath"
	"testing"

	"github.com/eli0shin/artifacts/apps/published-artifact/internal/store"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestCatalogQueriesAreTracedAsSQLiteClientSpans(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	directory := t.TempDir()
	catalog, err := store.Open(t.Context(), filepath.Join(directory, "artifacts.db"), filepath.Join(directory, "versions"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = catalog.Close() })
	if _, err := catalog.ListArtifacts(t.Context()); err != nil {
		t.Fatal(err)
	}

	var listArtifacts sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() == "SELECT artifacts" {
			listArtifacts = span
		}
	}
	if listArtifacts == nil {
		t.Fatalf("no SELECT artifacts span among %v", spanNames(recorder.Ended()))
	}
	if listArtifacts.SpanKind() != trace.SpanKindClient {
		t.Errorf("span kind = %v, want client", listArtifacts.SpanKind())
	}
	attributes := map[attribute.Key]string{}
	for _, kv := range listArtifacts.Attributes() {
		attributes[kv.Key] = kv.Value.Emit()
	}
	for key, want := range map[attribute.Key]string{
		"db.system.name":     "sqlite",
		"db.operation.name":  "SELECT",
		"db.collection.name": "artifacts",
		"db.query.summary":   "SELECT artifacts",
	} {
		if attributes[key] != want {
			t.Errorf("%s = %q, want %q", key, attributes[key], want)
		}
	}
	if attributes["db.query.text"] == "" {
		t.Error("db.query.text is empty")
	}
}

func spanNames(spans []sdktrace.ReadOnlySpan) []string {
	names := make([]string, 0, len(spans))
	for _, span := range spans {
		names = append(names, span.Name())
	}
	return names
}
