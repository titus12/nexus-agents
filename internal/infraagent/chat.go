package infraagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	chatRequestTimeout = 120 * time.Second
	maxChatBody        = 4 << 20
	maxErrorBody       = 2048
)

// LLMSettings points at an OpenAI-compatible chat endpoint. APIKey is only ever sent in the
// Authorization header and is redacted from every error message.
type LLMSettings struct {
	Model   string
	BaseURL string
	APIKey  string
	// KeyEnv names the environment variable APIKey was read from. It is only used in messages.
	KeyEnv string
}

// OpenAIChat is a ChatClient for OpenAI-compatible endpoints with function calling (DeepSeek
// among them).
type OpenAIChat struct {
	Settings LLMSettings
	HTTP     *http.Client
}

type wireToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type wireMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

func (c *OpenAIChat) Chat(ctx context.Context, messages []Message, tools []ToolSpec) (Message, error) {
	wire := make([]wireMessage, 0, len(messages))
	for _, message := range messages {
		item := wireMessage{Role: message.Role, Content: message.Content, ToolCallID: message.ToolCallID}
		for _, call := range message.ToolCalls {
			wireCall := wireToolCall{ID: call.ID, Type: "function"}
			wireCall.Function.Name = call.Name
			wireCall.Function.Arguments = call.Arguments
			item.ToolCalls = append(item.ToolCalls, wireCall)
		}
		wire = append(wire, item)
	}
	body := map[string]any{"model": c.Settings.Model, "temperature": 0, "messages": wire}
	if len(tools) > 0 {
		wireTools := make([]map[string]any, 0, len(tools))
		for _, tool := range tools {
			wireTools = append(wireTools, map[string]any{
				"type":     "function",
				"function": map[string]any{"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters},
			})
		}
		body["tools"] = wireTools
		body["tool_choice"] = "auto"
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Message{}, err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.Settings.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return Message{}, c.redact(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.Settings.APIKey)
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: chatRequestTimeout}
	}
	response, err := client.Do(request)
	if err != nil {
		return Message{}, c.redact(fmt.Errorf("LLM 请求失败: %w", err))
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		// The gateway's body can contain key details (such as a secret suffix); do not echo it.
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxErrorBody))
		return Message{}, fmt.Errorf("LLM 网关拒绝了 API 密钥（HTTP %d）：Nexus 使用的是环境变量 %s，请检查它的值是否有效（启动脚本里写死的旧密钥可能已失效）", response.StatusCode, c.keyEnvName())
	}
	if response.StatusCode != http.StatusOK {
		excerpt, _ := io.ReadAll(io.LimitReader(response.Body, maxErrorBody))
		return Message{}, c.redact(fmt.Errorf("LLM 请求失败: HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(excerpt))))
	}
	var decoded struct {
		Choices []struct {
			Message struct {
				Content   string         `json:"content"`
				ToolCalls []wireToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxChatBody)).Decode(&decoded); err != nil {
		return Message{}, c.redact(fmt.Errorf("解析 LLM 响应失败: %w", err))
	}
	if len(decoded.Choices) == 0 {
		return Message{}, errors.New("LLM 返回了空的 choices")
	}
	reply := Message{Role: "assistant", Content: decoded.Choices[0].Message.Content}
	for _, call := range decoded.Choices[0].Message.ToolCalls {
		reply.ToolCalls = append(reply.ToolCalls, ToolCall{ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments})
	}
	return reply, nil
}

func (c *OpenAIChat) redact(err error) error {
	key := strings.TrimSpace(c.Settings.APIKey)
	if err == nil || key == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "***"))
}

func (c *OpenAIChat) keyEnvName() string {
	if name := strings.TrimSpace(c.Settings.KeyEnv); name != "" {
		return name
	}
	return "LLM API 密钥变量"
}
