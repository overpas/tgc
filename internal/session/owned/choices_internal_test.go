package owned

import (
	"bufio"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/overpas/tgc/internal/wire"
)

const (
	blue            = "Blue"
	getSettings     = "get_settings"
	initializer     = "initialize"
	dontAskText     = "Don't ask"
	acceptEditsText = "Accept edits"
	opusText        = "Opus 5.5"
	highEffort      = "high"
	setModel        = "set_model"
)

const startAnswer = `{"type":"control_response","response":{"subtype":"success",` +
	`"request_id":"req_1","response":{"current_permission_mode":"dontAsk","models":[` +
	`{"value":"default","resolvedModel":"claude-opus-5-5","displayName":"Default (recommended)",` +
	`"description":"Opus 5.5 · Best for everyday, complex tasks","supportsEffort":true,` +
	`"supportedEffortLevels":["low","medium","high","xhigh","max"]},` +
	`{"value":"opus","displayName":"Opus 5.5","description":"Most capable","supportsEffort":true,` +
	`"supportedEffortLevels":["low","medium","high","xhigh","max"]},` +
	`{"value":"sonnet","displayName":"Sonnet 5.5","description":"Fast","supportsEffort":true,` +
	`"supportedEffortLevels":["low","medium","high"]},` +
	`{"value":"haiku","displayName":"Haiku 5.5","description":"Quickest","supportsEffort":false,` +
	`"supportedEffortLevels":[]},` +
	`{"value":"claude-opus-4-8","displayName":"Opus 4.8","description":"Older",` +
	`"supportsEffort":false,"supportedEffortLevels":[]}]}}}`

func TestSessionReportsChoicesOfTheStartAnswer(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			node, _ := wire.Parse(scanner.Bytes())
			if node.Path("request", "subtype").Text() == initializer {
				_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")
			}

			if node.Path("request", "subtype").Text() == getSettings {
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`",`+
					`"response":{"applied":{"model":"claude-opus-5-5","effort":"high"}}}}`+"\n")
			}
		}

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	modes, _ := session.Setting(SettingMode)
	models, _ := session.Setting(SettingModel)

	session.Stop()

	modeLabels := make([]string, 0, len(modes.Choices))

	for _, choice := range modes.Choices {
		modeLabels = append(modeLabels, choice.Label)

		if choice.Current {
			t.Fatalf("choice %s is current, want none for the mode dontAsk", choice.Label)
		}
	}

	if !reflect.DeepEqual(modeLabels, []string{"Default", acceptEditsText, "Plan", "Auto"}) ||
		modes.Current != dontAskText {
		t.Fatalf("modes = %+v, want four labels and the current mode Don't ask", modes)
	}

	if models.Current != opusText || len(models.Choices) != 4 ||
		models.Choices[0].Label != "Default" || !models.Choices[0].Current ||
		models.Choices[0].Line != "Default (recommended): Opus 5.5 · Best for everyday, complex tasks" ||
		models.Choices[3].Label != "Haiku" {
		t.Fatalf("models = %+v, want the short models with Default current", models)
	}
}

func TestSessionReportsEffortsAndMatchesNamesOfChoices(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			node, _ := wire.Parse(scanner.Bytes())
			if node.Path("request", "subtype").Text() == initializer {
				_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")
			}

			if node.Path("request", "subtype").Text() == getSettings {
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`",`+
					`"response":{"applied":{"model":"claude-opus-5-5","effort":"high"}}}}`+"\n")
			}
		}

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	efforts, _ := session.Setting(SettingEffort)
	typed, found := session.Match(SettingModel, "Claude-Opus-4-8")
	mode, modeFound := session.Match(SettingMode, "accept EDITS")
	_, unknown := session.Match(SettingEffort, "ultra")

	session.Stop()

	if efforts.Current != highEffort || len(efforts.Choices) != 5 || !efforts.Choices[2].Current {
		t.Fatalf("efforts = %+v, want five levels with high current", efforts)
	}

	if !found || typed != "claude-opus-4-8" || !modeFound || mode != "acceptEdits" || unknown {
		t.Fatalf("matches = %q %v, %q %v, %v", typed, found, mode, modeFound, unknown)
	}
}

func TestSessionChangesModeModelAndEffort(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 16)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			lines <- scanner.Text()

			node, _ := wire.Parse(scanner.Bytes())
			callID := node.Key("request_id").Text()

			head := `{"type":"control_response","response":{"request_id":"` + callID + `",`

			switch node.Path("request", "subtype").Text() {
			case initializer:
				_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")
			case getSettings:
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success","response":`+
					`{"applied":{"model":"claude-opus-5-5","effort":null}}}}`+"\n")
			case setModel:
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success","response":`+
					`{"model":"claude-sonnet-5-5"}}}`+"\n")
			default:
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success"}}`+"\n")
			}
		}

		close(lines)

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	mode, modeErr := session.Change(SettingMode, "plan")
	model, modelErr := session.Change(SettingModel, "sonnet")
	effort, effortErr := session.Change(SettingEffort, "max")

	session.Stop()

	if modeErr != nil || modelErr != nil || effortErr != nil || mode != "Plan" ||
		model != "Sonnet 5.5" || effort != "max" {
		t.Fatalf("changes = %q %v, %q %v, %q %v", mode, modeErr, model, modelErr, effort, effortErr)
	}

	var sent []string

	for line := range lines {
		if !strings.Contains(line, getSettings) && !strings.Contains(line, initializer) {
			sent = append(sent, line)
		}
	}

	want := []string{
		`{"request":{"mode":"plan","subtype":"set_permission_mode"},` +
			`"request_id":"req_3","type":"control_request"}`,
		`{"request":{"model":"sonnet","subtype":"set_model"},` +
			`"request_id":"req_4","type":"control_request"}`,
		`{"request":{"settings":{"effortLevel":"max"},"subtype":"apply_flag_settings"},` +
			`"request_id":"req_6","type":"control_request"}`,
	}

	if !reflect.DeepEqual(sent, want) {
		t.Fatalf("lines = %v, want %v", sent, want)
	}
}

func TestSessionReportsTheRefusalOfAChangeAndKeepsTheValue(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			node, _ := wire.Parse(scanner.Bytes())
			head := `{"type":"control_response","response":{"request_id":"` +
				node.Key("request_id").Text() + `",`

			switch node.Path("request", "subtype").Text() {
			case initializer:
				_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")
			case getSettings:
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success","response":`+
					`{"applied":{"model":"claude-opus-5-5"}}}}`+"\n")
			case setModel:
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"error",`+
					`"error":"Model not found","error_code":"not_found"}}`+"\n")
			}
		}

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	_, refusedErr := session.Change(SettingModel, "nothing")
	options, _ := session.Setting(SettingModel)

	session.Stop()

	if refusedErr == nil || refusedErr.Error() != "Model not found" || options.Current != opusText {
		t.Fatalf("refusal = %v, current %q, want the text of Claude Code and Opus 5.5",
			refusedErr, options.Current)
	}
}

func TestSessionPrefersTheExactModelOverTheDefaultThatResolvesToTheSameModel(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			node, _ := wire.Parse(scanner.Bytes())
			if node.Path("request", "subtype").Text() == initializer {
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"req_1","response":{`+
					`"current_permission_mode":"auto","models":[`+
					`{"value":"default","resolvedModel":"claude-opus-5-5",`+
					`"displayName":"Default (recommended)","description":"Opus 5.5",`+
					`"supportsEffort":true,"supportedEffortLevels":["low"]},`+
					`{"value":"opus","resolvedModel":"claude-opus-5-5","displayName":"Opus 5.5",`+
					`"description":"Most capable","supportsEffort":true,`+
					`"supportedEffortLevels":["low"]}]}}}`+"\n")
			}

			if node.Path("request", "subtype").Text() == getSettings {
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`",`+
					`"response":{"applied":{"model":"claude-opus-5-5"}}}}`+"\n")
			}
		}

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	models, _ := session.Setting(SettingModel)

	session.Stop()

	if models.Current != opusText || !models.Choices[1].Current || models.Choices[0].Current {
		t.Fatalf("models = %+v, want Opus current and not Default", models)
	}
}

func TestSessionStatusFollowsTheModelWithoutARequestToClaudeCode(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 16)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		effort := highEffort

		for scanner.Scan() {
			lines <- scanner.Text()

			node, _ := wire.Parse(scanner.Bytes())
			head := `{"type":"control_response","response":{"request_id":"` +
				node.Key("request_id").Text() + `",`

			switch node.Path("request", "subtype").Text() {
			case initializer:
				_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")
			case getSettings:
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success","response":`+
					`{"applied":{"model":"claude-opus-5-5","effort":"`+effort+`"}}}}`+"\n")
			case setModel:
				effort = "low"

				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success"}}`+"\n")
			}
		}

		close(lines)

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	started := session.SettingLabels()

	_, sonnetErr := session.Change(SettingModel, "sonnet")
	sonnet := session.SettingLabels()

	_, haikuErr := session.Change(SettingModel, "haiku")
	haiku := session.SettingLabels()

	session.Stop()

	if sonnetErr != nil || haikuErr != nil {
		t.Fatalf("changes = %v, %v", sonnetErr, haikuErr)
	}

	if started != (SettingLabels{Model: opusText, Effort: highEffort, Mode: dontAskText}) ||
		sonnet != (SettingLabels{Model: "Sonnet 5.5", Effort: "low", Mode: dontAskText}) ||
		haiku != (SettingLabels{Model: "Haiku 5.5", Effort: "", Mode: dontAskText}) {
		t.Fatalf("statuses = %+v, %+v, %+v", started, sonnet, haiku)
	}

	requests := 0
	for range lines {
		requests++
	}

	if requests != 6 {
		t.Fatalf("requests = %d, want only the start and the two changes with their settings", requests)
	}
}
