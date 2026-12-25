package logger

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/requestid"
)

func TestRedaction(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		var buf bytes.Buffer
		log := New(config.Log{Level: "warn", Format: format}, &buf, "private-value")
		log.Info("ignored")
		log.Error("failed", "error", errors.New("connection failed: private-value"), "panic", "private-value")
		if strings.Contains(buf.String(), "private-value") || strings.Contains(buf.String(), "ignored") || !strings.Contains(buf.String(), "connection failed") {
			t.Fatal(buf.String())
		}
		if format == "json" && !json.Valid(buf.Bytes()) {
			t.Fatal(buf.String())
		}
	}
}

func TestContextFields(t *testing.T) {
	var buf bytes.Buffer
	log := New(config.Log{Level: "info", Format: "json"}, &buf).With("service", "test")
	ctx := requestid.With(t.Context(), "abc")
	log.InfoContext(ctx, "first")
	log.InfoContext(ctx, "second", "request_id", "abc")
	if strings.Count(buf.String(), `"request_id":"abc"`) != 2 {
		t.Fatal(buf.String())
	}
}
