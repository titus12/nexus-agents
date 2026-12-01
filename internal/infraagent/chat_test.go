package infraagent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIChatSendsToolsAndParsesToolCalls(t *testing.T) {
	var captured map[string]any
	var authorization, path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		path = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &captured)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"installing","tool_calls":[{"id":"call_1","type":"function","function":{"name":"run_command","arguments":"{\"command\":\"uv --version\"}"}}]}}]}`)
	}))
	defer server.Close()

	chat := &OpenAIChat{Settings: LLMSettings{Model: "deepseek-test", BaseURL: server.URL + "/v1", APIKey: "test-key"}}
	reply, err := chat.Chat(context.Background(), []Message{
		{Role: "system", Content: "rules"},
		{Role: "user", Content: "install"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "c0", Name: "run_command", Arguments: `{"command":"x"}`}}},
		{Role: "tool", ToolCallID: "c0", Content: "exit code: 0"},
	}, agentTools)
	if err != nil {
		t.Fatal(err)
	}
	if authorization != "Bearer test-key" || path != "/v1/chat/completions" {
		t.Fatalf("request = %q %q", authorization, path)
	}
	if captured["model"] != "deepseek-test" || captured["temperature"] != float64(0) {
		t.Fatalf("body = %#v", captured)
	}
	tools, _ := captured["tools"].([]any)
	if len(tools) != 3 {
		t.Fatalf("tools = %#v", captured["tools"])
	}
	messages, _ := captured["messages"].([]any)
	assistant, _ := messages[2].(map[string]any)
	calls, _ := assistant["tool_calls"].([]any)
	if len(calls) != 1 || calls[0].(map[string]any)["type"] != "function" {
		t.Fatalf("assistant message = %#v", assistant)
	}
	tool, _ := messages[3].(map[string]any)
	if tool["tool_call_id"] != "c0" {
		t.Fatalf("tool message = %#v", tool)
	}
	if reply.Content != "installing" || len(reply.ToolCalls) != 1 || reply.ToolCalls[0].Name != "run_command" || !strings.Contains(reply.ToolCalls[0].Arguments, "uv --version") {
		t.Fatalf("reply = %#v", reply)
	}
}

func TestOpenAIChatErrorsNeverContainTheAPIKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"invalid key sk-very-secret-key"}`)
	}))
	defer server.Close()

	chat := &OpenAIChat{Settings: LLMSettings{Model: "m", BaseURL: server.URL, APIKey: "sk-very-secret-key"}}
	_, err := chat.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "sk-very-secret-key") {
		t.Fatalf("the API key leaked into the error: %v", err)
	}
}

func TestOpenAIChatRejectsEmptyResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[]}`)
	}))
	defer server.Close()
	chat := &OpenAIChat{Settings: LLMSettings{Model: "m", BaseURL: server.URL, APIKey: "k"}}
	if _, err := chat.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil); err == nil {
		t.Fatal("an empty choices list must be an error")
	}
}

func TestOpenAIChatAuthFailureNamesTheVariableAndDoesNotEchoTheGatewayBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"code":-1,"msg":"auth api_key failed: api_key cache of secret_suffix b40e868f91adda0f4a1bb91d698bd032 not found"}`)
	}))
	defer server.Close()

	chat := &OpenAIChat{Settings: LLMSettings{Model: "m", BaseURL: server.URL, APIKey: "k", KeyEnv: "DEEPSEEK_API_KEY"}}
	_, err := chat.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil)
	if err == nil {
		t.Fatal("want an error")
	}
	message := err.Error()
	if !strings.Contains(message, "401") || !strings.Contains(message, "DEEPSEEK_API_KEY") {
		t.Fatalf("the error must say the key was refused and which variable holds it: %s", message)
	}
	if strings.Contains(message, "b40e868f91adda0f4a1bb91d698bd032") || strings.Contains(message, "secret_suffix") {
		t.Fatalf("the gateway's key details must not be shown in the UI: %s", message)
	}
}
