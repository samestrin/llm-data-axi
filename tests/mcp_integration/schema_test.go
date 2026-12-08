// Package mcp_integration checks the MCP server from OUTSIDE its own package.
//
// The in-package tests in internal/data/mcpserver call GetToolDefinitions and
// ExecuteHandler directly. These drive the shipped binary over real stdio
// instead, so they cover the wiring that the in-package tests cannot see: the
// SDK registration loop in cmd/llm-data-mcp, JSON-RPC framing, and the exec of
// the CLI itself.
package mcp_integration

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	mcpserver "github.com/samestrin/llm-data-axi/v2/internal/data/mcpserver"
)

// portedToolCount is the size of the set carried over from llm-support by the
// Phase 2 port rule. llm-tools asserted 77 here; llm-data shipped the 24 tools
// that the cadence skills actually call, minus the four that moved back to
// cadence in epic 11.2 T3 (plan_type, project_components, tier_classifier,
// diff_smell). Epic 20 added five: markdown_headers, markdown_section,
// markdown_frontmatter, markdown_tasks and json_query. EST-11125 added
// markdown_codeblocks, the one markdown subcommand llm-tools had that
// llm-data did not.
const portedToolCount = 26

func TestToolCount(t *testing.T) {
	if got := len(mcpserver.GetToolDefinitions()); got != portedToolCount {
		t.Errorf("expected %d llm-data tools, got %d", portedToolCount, got)
	}
}

func TestToolSchemasDeclarePropertiesAndType(t *testing.T) {
	for _, tool := range mcpserver.GetToolDefinitions() {
		var schema map[string]interface{}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Errorf("tool %s has an invalid schema: %v", tool.Name, err)
			continue
		}
		if schemaType, ok := schema["type"].(string); !ok || schemaType != "object" {
			t.Errorf("tool %s schema type should be 'object', got %v", tool.Name, schema["type"])
		}
		if _, ok := schema["properties"]; !ok {
			t.Errorf("tool %s schema is missing 'properties'", tool.Name)
		}
	}
}

func TestToolPrefixes(t *testing.T) {
	const want = "llm_data_"
	for _, tool := range mcpserver.GetToolDefinitions() {
		if !strings.HasPrefix(tool.Name, want) {
			t.Errorf("tool %s should carry the %q prefix", tool.Name, want)
		}
	}
}

func TestToolDescriptions(t *testing.T) {
	for _, tool := range mcpserver.GetToolDefinitions() {
		if len(tool.Description) < 20 {
			t.Errorf("tool %s has a %d-character description", tool.Name, len(tool.Description))
		}
	}
}

// --- end-to-end over stdio ---

// repoRoot walks up from this test file to the module root.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this test file")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
}

// builtBinaries returns the CLI and MCP paths from build/, skipping when they
// are absent. CI runs `make build` before `go test` for exactly this reason.
func builtBinaries(t *testing.T) (cli, mcp string) {
	t.Helper()
	root := repoRoot(t)
	cli = filepath.Join(root, "build", "llm-data")
	mcp = filepath.Join(root, "build", "llm-data-mcp")
	for _, p := range []string{cli, mcp} {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("run `make build` first; %s is missing", p)
		}
	}
	return cli, mcp
}

type rpcResponse struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

// expectedIDs returns the "id" of every request that asks for a response.
// A notification carries none and is skipped.
func expectedIDs(requests []string) map[int]bool {
	want := make(map[int]bool)
	for _, r := range requests {
		var probe struct {
			ID *int `json:"id"`
		}
		if err := json.Unmarshal([]byte(r), &probe); err == nil && probe.ID != nil {
			want[*probe.ID] = true
		}
	}
	return want
}

// speak runs the MCP server, writes the given JSON-RPC lines to its stdin, and
// returns every response keyed by id.
//
// It waits for every expected id to arrive rather than sleeping a fixed
// interval before closing stdin. A 500ms settle was enough on an ordinary run
// and NOT enough under -race, where it failed with "no response to tools/list";
// a timing-dependent test that passes locally and fails in CI is worse than no
// test, so the wait is on the condition, not on the clock.
func speak(t *testing.T, requests []string) map[int]rpcResponse {
	t.Helper()
	cli, mcp := builtBinaries(t)
	// Points the server at the freshly built CLI rather than whatever happens
	// to be installed, so this test cannot pass against a stale binary.
	// LLM_DATA_MCP_AXI is cleared so an exported value cannot change which
	// encoding the default-format assertions see.
	env := append(os.Environ(), "LLM_DATA_BINARY="+cli, "LLM_DATA_MCP_AXI=")
	return speakWith(t, mcp, env, requests)
}

// speakWith is speak against a chosen server binary and environment, so a
// test can exercise the binary lookup itself (epic 09 T4) instead of the
// LLM_DATA_BINARY override. stderr is captured: a server that dies at startup
// says why there, and a failure message without it hides the actual error.
func speakWith(t *testing.T, mcp string, env []string, requests []string) map[int]rpcResponse {
	t.Helper()
	cmd := exec.Command(mcp)
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	want := expectedIDs(requests)

	var mu sync.Mutex
	got := make(map[int]rpcResponse)
	allSeen := make(chan struct{})
	scannerDone := make(chan struct{})

	go func() {
		defer close(scannerDone)
		var closed bool
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var resp rpcResponse
			if err := json.Unmarshal([]byte(line), &resp); err != nil {
				continue
			}
			if resp.ID == 0 {
				continue
			}
			mu.Lock()
			got[resp.ID] = resp
			complete := len(got) >= len(want)
			mu.Unlock()
			if complete && !closed {
				closed = true
				close(allSeen)
			}
		}
	}()

	for _, r := range requests {
		if _, err := stdin.Write([]byte(r + "\n")); err != nil {
			t.Fatal(err)
		}
	}

	select {
	case <-allSeen:
	case <-scannerDone:
		// The server exited, so no further response can arrive. Fail now
		// rather than waiting out the full timeout on a dead server.
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n < len(want) {
			_ = cmd.Process.Kill()
			// Wait joins the stderr copy goroutine before the buffer is read.
			_ = cmd.Wait()
			t.Fatalf("server exited after %d of %d responses; stderr: %s", n, len(want), stderr.String())
			return nil
		}
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		<-scannerDone
		_ = cmd.Wait()
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("only %d of %d responses arrived within 30s; stderr: %s", len(got), len(want), stderr.String())
		return nil
	}

	// Closing stdin ends the server, which ends the scanner loop.
	_ = stdin.Close()
	<-scannerDone
	_ = cmd.Wait()

	mu.Lock()
	defer mu.Unlock()
	out := make(map[int]rpcResponse, len(got))
	for k, v := range got {
		out[k] = v
	}
	return out
}

const initRequest = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"integration","version":"1"}}}`
const initNotification = `{"jsonrpc":"2.0","method":"notifications/initialized"}`

func TestServerListsEveryPortedToolOverStdio(t *testing.T) {
	got := speak(t, []string{
		initRequest,
		initNotification,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	})

	resp, ok := got[2]
	if !ok {
		t.Fatal("no response to tools/list")
	}
	var payload struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(resp.Result, &payload); err != nil {
		t.Fatalf("tools/list result: %v", err)
	}
	if len(payload.Tools) != portedToolCount {
		t.Errorf("the running server advertises %d tools, want %d", len(payload.Tools), portedToolCount)
	}
	for _, tool := range payload.Tools {
		if strings.HasPrefix(tool.Name, "llm_data_extract_") {
			t.Errorf("the running server still advertises %s, which moved to llm-extract-axi", tool.Name)
		}
		switch tool.Name {
		case "llm_data_plan_type", "llm_data_project_components", "llm_data_tier_classifier", "llm_data_diff_smell":
			t.Errorf("the running server still advertises %s, which moved to cadence (epic 11.2 T3)", tool.Name)
		}
	}
}

// A call to a tool that moved to llm-extract-axi must be rejected, not run.
func TestRemovedExtractToolCallIsRejectedOverStdio(t *testing.T) {
	got := speak(t, []string{
		initRequest,
		initNotification,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"llm_data_extract_links","arguments":{"url":"http://127.0.0.1:1"}}}`,
	})
	resp, ok := got[2]
	if !ok {
		t.Fatal("no response to tools/call")
	}
	// The error itself must name the unknown tool; a bare "any error" would
	// still pass if the tool were registered and failed for another reason.
	if len(resp.Error) == 0 {
		t.Fatalf("tools/call llm_data_extract_links was not rejected: %s", resp.Result)
	}
	if !strings.Contains(strings.ToLower(string(resp.Error)), "unknown tool") {
		t.Errorf("rejection does not say unknown tool: %s", resp.Error)
	}
}

// A call to a tool that moved to cadence (epic 11.2 T3) must fail over the
// wire with the same moved-command text the CLI prints, naming the cadence
// replacement — not "unknown tool", which tells an agent nothing about where
// the command went, and not a result that reads as success.
func TestMovedToolCallNamesCadenceOverStdio(t *testing.T) {
	got := speak(t, []string{
		initRequest,
		initNotification,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"llm_data_plan_type","arguments":{}}}`,
	})
	resp, ok := got[2]
	if !ok {
		t.Fatal("no response to tools/call")
	}
	var result struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("tools/call result: %v\n%s", err, resp.Result)
	}
	if !result.IsError || len(result.Content) == 0 {
		t.Fatalf("want an error result with content, got: %s", resp.Result)
	}
	want := `command "plan-type" has moved to cadence: run "cadence plan type" instead`
	if !strings.Contains(result.Content[0].Text, want) {
		t.Errorf("rejection does not carry the moved-command text %q: %s", want, result.Content[0].Text)
	}
}

// A CLI failure must reach the client as an error result carrying the CLI's
// own error payload. The server used to send it with isError false, so an
// agent checking isError was told a grep of a missing path succeeded.
func TestToolCallFailureIsAnErrorResultOverStdio(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	call, err := json.Marshal(map[string]interface{}{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]interface{}{
			"name":      "llm_data_grep",
			"arguments": map[string]interface{}{"pattern": "foo", "paths": []string{missing}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := speak(t, []string{initRequest, initNotification, string(call)})
	resp, ok := got[2]
	if !ok {
		t.Fatal("no response to tools/call")
	}
	var result struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("tools/call result: %v\n%s", err, resp.Result)
	}
	if !result.IsError {
		t.Errorf("a failed grep was reported with isError false: %s", resp.Result)
	}
	if len(result.Content) == 0 || !strings.Contains(result.Content[0].Text, "path not found") || !strings.Contains(result.Content[0].Text, missing) {
		t.Errorf("the CLI's error payload naming the path did not reach the client: %s", resp.Result)
	}
}

// The end-to-end proof of the MCP encoding. llm-tools appended "--json --min"
// unconditionally, so no MCP client could ever obtain TOON no matter what the
// CLI supported. Epic 03 T6 made TOON the default: a client that sends no
// format gets TOON, and one that sends format=json still gets JSON.
func TestToolCallHonoursTheFormatArgumentOverStdio(t *testing.T) {
	got := speak(t, []string{
		initRequest,
		initNotification,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"llm_data_math","arguments":{"expression":"2+2"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"llm_data_math","arguments":{"expression":"6*7","format":"json"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"llm_data_math","arguments":{"expression":"5*5","format":"axi"}}}`,
	})

	text := func(id int) string {
		t.Helper()
		resp, ok := got[id]
		if !ok {
			t.Fatalf("no response to request %d", id)
		}
		var payload struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(resp.Result, &payload); err != nil {
			t.Fatalf("request %d result: %v", id, err)
		}
		if payload.IsError {
			t.Fatalf("request %d returned an error: %s", id, resp.Result)
		}
		if len(payload.Content) == 0 {
			t.Fatalf("request %d returned no content", id)
		}
		return payload.Content[0].Text
	}

	// TOON for math is "expression: ...\nresult: ..."; asserting the key line
	// rather than "not JSON" means an empty or garbled reply cannot pass.
	defaultOut := strings.TrimSpace(text(2))
	if strings.HasPrefix(defaultOut, "{") || !strings.Contains(defaultOut, "result: 4") {
		t.Errorf("a call with no format did not return TOON with the result: %q", defaultOut)
	}

	jsonOut := strings.TrimSpace(text(3))
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(jsonOut), &parsed); err != nil {
		t.Errorf("format=json did not return JSON: %q (%v)", jsonOut, err)
	} else if fmt.Sprint(parsed["result"]) != "42" {
		t.Errorf("6*7 did not reach the CLI: %q", jsonOut)
	}

	axiOut := strings.TrimSpace(text(4))
	if strings.HasPrefix(axiOut, "{") || !strings.Contains(axiOut, "result: 25") {
		t.Errorf("format=axi did not return TOON with the result: %q", axiOut)
	}
}
