package owned

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/overpas/tgc/internal/wire"
)

const (
	assistantModel    = "haiku"
	toolServerName    = "tgc"
	subtypeToolServer = "mcp_message"
	toolPrefix        = "mcp__" + toolServerName + "__"
	keyResult         = "result"
	keyName           = "name"
	keyMessage        = "message"
	keyText           = "text"
	keyDescription    = "description"
	unknownMethodCode = -32601
)

type Parameter struct {
	Name        string
	Description string
	Required    bool
}

type Tool struct {
	Name        string
	Description string
	Parameters  []Parameter
}

type AssistantSpec struct {
	Instructions string
	Tools        []Tool
}

func assistantArgs(sessionID string, spec AssistantSpec) ([]string, error) {
	servers, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			toolServerName: map[string]any{typeKey: "sdk", keyName: toolServerName},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("encode the tool server: %w", err)
	}

	allowed := make([]string, 0, len(spec.Tools))
	for _, tool := range spec.Tools {
		allowed = append(allowed, toolPrefix+tool.Name)
	}

	return sessionArgs(false, sessionID,
		"--model", assistantModel,
		"--tools", "",
		"--strict-mcp-config",
		"--setting-sources", "",
		"--no-session-persistence",
		"--allowedTools", strings.Join(allowed, ","),
		"--system-prompt", spec.Instructions,
		"--mcp-config", string(servers),
	), nil
}

func (s *Session) serveTools(tools []Tool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.tools = tools
}

func (s *Session) setStartModel(model string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.catalog.modelKey = model
}

func (s *Session) servedTools() []Tool {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.tools
}

func (s *Session) AnswerTool(requestID, text string, failed bool) error {
	s.mutex.Lock()
	callID, ok := s.toolCalls[requestID]
	delete(s.toolCalls, requestID)
	s.mutex.Unlock()

	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownRequest, requestID)
	}

	result := map[string]any{"content": []any{map[string]any{typeKey: keyText, keyText: text}}}
	if failed {
		result["isError"] = true
	}

	return s.answerMessage(requestID, callID, keyResult, result)
}

func (s *Session) answerMessage(requestID string, callID any, key string, value any) error {
	return s.respond(requestID, map[string]any{
		"mcp_response": map[string]any{"jsonrpc": "2.0", "id": callID, key: value},
	})
}

func (s *Session) handleToolServer(node wire.Node) {
	tools := s.servedTools()
	if len(tools) == 0 {
		return
	}

	requestID := node.Key(keyRequestID).Text()
	message := node.Path(keyRequest, keyMessage)
	callID := message.Key("id")

	if !callID.Exists() {
		_ = s.answerMessage(requestID, 0, keyResult, map[string]any{})

		return
	}

	switch message.Key("method").Text() {
	case "initialize":
		_ = s.answerMessage(requestID, callID.Raw(), keyResult, map[string]any{
			"protocolVersion": message.Path("params", "protocolVersion").Raw(),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{keyName: toolServerName, "version": "1"},
		})
	case "tools/list":
		_ = s.answerMessage(requestID, callID.Raw(), keyResult, map[string]any{
			"tools": listedTools(tools),
		})
	case "tools/call":
		s.askToolCall(requestID, callID.Raw(), message.Key("params"))
	default:
		_ = s.answerMessage(requestID, callID.Raw(), keyError, map[string]any{
			"code": unknownMethodCode, keyMessage: "Method not found",
		})
	}
}

func (s *Session) askToolCall(requestID string, callID any, params wire.Node) {
	event := newEvent(EventToolCall)
	event.Request = Request{ID: requestID, Tool: params.Key(keyName).Text(), Summary: ""}
	event.Arguments = map[string]string{}

	given, _ := params.Key("arguments").Raw().(map[string]any)

	for name, value := range given {
		if text, isText := value.(string); isText {
			event.Arguments[name] = text
		}
	}

	s.mutex.Lock()
	s.toolCalls[requestID] = callID
	s.mutex.Unlock()

	s.emit(event)
}

func listedTools(tools []Tool) []any {
	listed := make([]any, 0, len(tools))

	for _, tool := range tools {
		properties := map[string]any{}
		required := []string{}

		for _, parameter := range tool.Parameters {
			properties[parameter.Name] = map[string]any{
				typeKey: "string", keyDescription: parameter.Description,
			}

			if parameter.Required {
				required = append(required, parameter.Name)
			}
		}

		listed = append(listed, map[string]any{
			keyName: tool.Name, keyDescription: tool.Description,
			"inputSchema": map[string]any{
				typeKey: "object", "properties": properties, "required": required,
			},
		})
	}

	return listed
}
