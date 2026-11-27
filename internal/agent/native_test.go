package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A model behind an endpoint that refuses tools: the kernel learns it, answers without tools, and
// does not send tools to it again.
func TestNoToolsFallback(t *testing.T) {
	var withTools, without int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		if _, ok := body["tools"]; ok {
			withTools++
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"This model does not support tools / function calling"}}`)
			return
		}
		without++
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer without tools\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	Configure([]Provider{{ID: "plain", Name: "Plain", Protocol: "openai", BaseURL: srv.URL}}, func(string) string { return "k" })
	defer Configure(nil, nil)
	req := Request{Ref: Ref{Kernel: "plain", Model: "m"}, System: "s", Prompt: "p", Cwd: t.TempDir()}
	for i := 0; i < 2; i++ {
		res, err := Run(context.Background(), req, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(res.Text, "answer without tools") {
			t.Fatalf("reply %q", res.Text)
		}
	}
	if withTools != 1 || without != 2 {
		t.Fatalf("requests with tools %d (want 1), without %d (want 2)", withTools, without)
	}
}
