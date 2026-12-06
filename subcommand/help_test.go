package subcommand

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/johtani/smarthome/subcommand/action/llm"
)

func TestNewHelpSubcommand(t *testing.T) {
	config := Config{
		Commands: Commands{
			Definitions: []Definition{
				{
					Name:        "sample",
					Description: "sample description",
					Factory:     NewDummySubcommand,
				},
			},
		},
	}

	sub := NewHelpSubcommand(NewHelpDefinition(), config)

	got, err := sub.Exec(context.Background(), "")
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if !strings.HasPrefix(got, "利用可能なコマンドは次の通りです\n") {
		t.Fatalf("help should start with guidance line, got: %q", got)
	}
	if !strings.Contains(got, "  sample : sample description\n") {
		t.Fatalf("help should include command list, got: %q", got)
	}
	if want := "commit: " + currentRevision() + "\nLLM model: disabled\n"; !strings.HasSuffix(got, want) {
		t.Fatalf("help = %q, want suffix %q", got, want)
	}
}

func TestHelpModel(t *testing.T) {
	legacy := llm.Config{Endpoint: "http://llm.invalid/v1", Model: "local-model"}
	tests := []struct {
		name   string
		mode   string
		status int
		body   string
		want   string
	}{
		{name: "legacy", mode: ResolverModeLegacy, want: "local-model"},
		{name: "DSPy", mode: ResolverModeDSPy, status: http.StatusOK, body: `{"model":"openai/local-dspy"}`, want: "openai/local-dspy"},
		{name: "d1 and DSPy", mode: ResolverModeDSPy, status: http.StatusOK, body: `{"d1_model":"d1-2B-GGUF","model":"openai/local-dspy"}`, want: "d1-2B-GGUF, openai/local-dspy"},
		{name: "DSPy unavailable", mode: ResolverModeDSPy, status: http.StatusServiceUnavailable, want: "legacy fallback: local-model (DSPy unavailable)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.mode == ResolverModeLegacy {
					t.Error("legacy help contacted DSPy")
					return
				}
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/resolver/healthz" {
					t.Errorf("request = %s %s, want GET /resolver/healthz", r.Method, r.URL.RequestURI())
				}
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			config := Config{
				LLM:      legacy,
				Resolver: ResolverConfig{Mode: tt.mode, DSPyEndpoint: server.URL + "/resolver/resolve?unused=value"},
			}
			cmd := NewHelpSubcommand(NewHelpDefinition(), config)
			got, err := cmd.Exec(context.Background(), "")
			if err != nil {
				t.Fatalf("Exec() error = %v", err)
			}
			if want := "commit: " + currentRevision() + "\nLLM model: " + tt.want + "\n"; !strings.HasSuffix(got, want) {
				t.Fatalf("help = %q, want suffix %q", got, want)
			}
		})
	}
}
