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
	blue        = "Blue"
	getSettings = "get_settings"
)

const startAnswer = `{"type":"control_response","response":{"subtype":"success",` +
	`"request_id":"req_init","response":{"current_permission_mode":"dontAsk","models":[` +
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
			if node.Path("request", "subtype").Text() == getSettings {
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`",`+
					`"response":{"applied":{"model":"claude-opus-5-5","effort":"high"}}}}`+"\n")
			}
		}

		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")

	err = session.awaitStart()
	if err != nil {
		t.Fatal(err)
	}

	modes, _ := session.Options(SettingMode)
	models, _ := session.Options(SettingModel)

	session.Stop()

	modeLabels := make([]string, 0, len(modes.Choices))

	for _, choice := range modes.Choices {
		modeLabels = append(modeLabels, choice.Label)

		if choice.Current {
			t.Fatalf("choice %s is current, want none for the mode dontAsk", choice.Label)
		}
	}

	if !reflect.DeepEqual(modeLabels, []string{"Default", "Accept edits", "Plan", "Auto"}) ||
		modes.Current != "Don't ask" {
		t.Fatalf("modes = %+v, want four labels and the current mode Don't ask", modes)
	}

	if models.Current != "Opus 5.5" || len(models.Choices) != 4 ||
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
			if node.Path("request", "subtype").Text() == getSettings {
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`",`+
					`"response":{"applied":{"model":"claude-opus-5-5","effort":"high"}}}}`+"\n")
			}
		}

		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")

	err = session.awaitStart()
	if err != nil {
		t.Fatal(err)
	}

	efforts, _ := session.Options(SettingEffort)
	typed, found := session.Match(SettingModel, "Claude-Opus-4-8")
	mode, modeFound := session.Match(SettingMode, "accept EDITS")
	_, unknown := session.Match(SettingEffort, "ultra")

	session.Stop()

	if efforts.Current != "high" || len(efforts.Choices) != 5 || !efforts.Choices[2].Current {
		t.Fatalf("efforts = %+v, want five levels with high current", efforts)
	}

	if !found || typed != "claude-opus-4-8" || !modeFound || mode != "acceptEdits" || unknown {
		t.Fatalf("matches = %q %v, %q %v, %v", typed, found, mode, modeFound, unknown)
	}
}

func TestSessionChangesModeModelAndEffortOrReportsTheRefusal(t *testing.T) {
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

			if callID == "req_init" {
				continue
			}

			head := `{"type":"control_response","response":{"request_id":"` + callID + `",`

			switch node.Path("request", "subtype").Text() {
			case getSettings:
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success","response":`+
					`{"applied":{"model":"claude-opus-5-5","effort":null}}}}`+"\n")
			case "set_model":
				if node.Path("request", "model").Text() == "nothing" {
					_, _ = io.WriteString(stdoutWriter, head+
						`"subtype":"error","error":"Model not found","error_code":"not_found"}}`+"\n")

					continue
				}

				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success","response":`+
					`{"model":"claude-sonnet-5-5"}}}`+"\n")
			default:
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success"}}`+"\n")
			}
		}

		close(lines)

		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")

	err = session.awaitStart()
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
		if !strings.Contains(line, getSettings) && !strings.Contains(line, "initialize") {
			sent = append(sent, line)
		}
	}

	want := []string{
		`{"request":{"mode":"plan","subtype":"set_permission_mode"},` +
			`"request_id":"req_2","type":"control_request"}`,
		`{"request":{"model":"sonnet","subtype":"set_model"},` +
			`"request_id":"req_3","type":"control_request"}`,
		`{"request":{"settings":{"effortLevel":"max"},"subtype":"apply_flag_settings"},` +
			`"request_id":"req_4","type":"control_request"}`,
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
			case getSettings:
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"success","response":`+
					`{"applied":{"model":"claude-opus-5-5"}}}}`+"\n")
			case "set_model":
				_, _ = io.WriteString(stdoutWriter, head+`"subtype":"error",`+
					`"error":"Model not found","error_code":"not_found"}}`+"\n")
			}
		}

		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")

	err = session.awaitStart()
	if err != nil {
		t.Fatal(err)
	}

	_, refusedErr := session.Change(SettingModel, "nothing")
	options, _ := session.Options(SettingModel)

	session.Stop()

	if refusedErr == nil || refusedErr.Error() != "Model not found" || options.Current != "Opus 5.5" {
		t.Fatalf("refusal = %v, current %q, want the text of Claude Code and Opus 5.5",
			refusedErr, options.Current)
	}
}

func TestSessionReportsQuestionsAndAnswersThemByQuestionText(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 8)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			lines <- scanner.Text()
		}

		close(lines)

		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	<-lines

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"q1","request":{`+
		`"subtype":"can_use_tool","tool_name":"AskUserQuestion","input":{"questions":[`+
		`{"question":"Which color?","header":"Color","options":[`+
		`{"label":"Red","description":"Warm"},{"label":"Blue","description":"Cool"}],`+
		`"multiSelect":false},`+
		`{"question":"Which fruits?","header":"Fruit","options":[`+
		`{"label":"Apple","description":"Round"},{"label":"Plum","description":"Purple"}],`+
		`"multiSelect":true}]},"tool_use_id":"toolu_1","requires_user_interaction":true}}`+"\n")

	event := <-session.Events()

	err = session.AnswerQuestion("q1", [][]string{{blue}, {"Apple", "Plum"}})
	if err != nil {
		t.Fatal(err)
	}

	answered := <-lines
	repeat := session.AnswerQuestion("q1", [][]string{{blue}})

	session.Stop()

	wantQuestions := []Question{
		{
			Header: "Color", Text: "Which color?", Multi: false,
			Options: []Option{{Label: "Red", Description: "Warm"}, {Label: blue, Description: "Cool"}},
		},
		{
			Header: "Fruit", Text: "Which fruits?", Multi: true,
			Options: []Option{
				{Label: "Apple", Description: "Round"}, {Label: "Plum", Description: "Purple"},
			},
		},
	}

	if event.Kind != EventQuestion || event.Request.ID != "q1" ||
		!reflect.DeepEqual(event.Questions, wantQuestions) {
		t.Fatalf("event = %+v, want a question event with both questions", event)
	}

	wantLine := `{"response":{"request_id":"q1","response":{"behavior":"allow","updatedInput":` +
		`{"answers":{"Which color?":"Blue","Which fruits?":"Apple, Plum"},"questions":[` +
		`{"header":"Color","multiSelect":false,"options":[{"description":"Warm","label":"Red"},` +
		`{"description":"Cool","label":"Blue"}],"question":"Which color?"},` +
		`{"header":"Fruit","multiSelect":true,"options":[{"description":"Round","label":"Apple"},` +
		`{"description":"Purple","label":"Plum"}],"question":"Which fruits?"}]}},` +
		`"subtype":"success"},"type":"control_response"}`

	if answered != wantLine || repeat == nil {
		t.Fatalf("answer line = %s, repeat = %v, want\n%s and a failure", answered, repeat, wantLine)
	}
}

func TestSessionReportsPlansAndAnswersApprovalOrRevision(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 8)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			lines <- scanner.Text()

			node, _ := wire.Parse(scanner.Bytes())
			if node.Key("type").Text() != "control_request" ||
				node.Key("request_id").Text() == "req_init" {
				continue
			}

			_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
				`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`"}}`+"\n")
		}

		close(lines)

		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	<-lines

	_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")

	err = session.awaitStart()
	if err != nil {
		t.Fatal(err)
	}

	<-lines

	_, modeErr := session.Change(SettingMode, "plan")

	<-lines

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"p1","request":{`+
		`"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":{"plan":"# Plan\n\nDo it",`+
		`"planFilePath":"/x/plan.md"},"tool_use_id":"toolu_2"}}`+"\n")
	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"p2","request":{`+
		`"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":{"plan":"Again"}}}`+"\n")

	first := <-session.Events()
	second := <-session.Events()

	approveErr := session.ApprovePlan("p1")
	approved := <-lines
	reviseErr := session.RevisePlan("p2", "Use less code")
	revised := <-lines

	session.Stop()

	if modeErr != nil || first.Kind != EventPlan || first.Text != "# Plan\n\nDo it" ||
		first.Request.ID != "p1" || first.Mode != "Don't ask" || second.Request.ID != "p2" {
		t.Fatalf("plans = %+v, %+v, want plan events that name the mode before Plan", first, second)
	}

	if approveErr != nil || reviseErr != nil ||
		approved != `{"response":{"request_id":"p1","response":{"behavior":"allow","updatedInput":`+
			`{"plan":"# Plan\n\nDo it","planFilePath":"/x/plan.md"}},"subtype":"success"},`+
			`"type":"control_response"}` ||
		revised != `{"response":{"request_id":"p2","response":{"behavior":"deny","message":`+
			`"Use less code"},"subtype":"success"},"type":"control_response"}` {
		t.Fatalf("lines = %s, %s", approved, revised)
	}
}

func TestSessionReportsCancelAndStoppedResultAfterInterrupt(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 8)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			lines <- scanner.Text()
		}

		close(lines)

		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	<-lines

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"b1","request":{`+
		`"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"}}}`+"\n")

	<-session.Events()

	interruptErr := session.Interrupt()
	interrupt := <-lines

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_cancel_request","request_id":"b1"}`+"\n")
	_, _ = io.WriteString(stdoutWriter, `{"type":"user","isReplay":true,"message":{"role":"user",`+
		`"content":"<local-command-stdout>Set model</local-command-stdout>"}}`+"\n")
	_, _ = io.WriteString(stdoutWriter, `{"type":"result","subtype":"error_during_execution",`+
		`"is_error":true,"terminal_reason":"aborted_streaming","errors":[]}`+"\n")
	_, _ = io.WriteString(stdoutWriter, `{"type":"result","subtype":"error_during_execution",`+
		`"is_error":true,"result":"Boom"}`+"\n")

	cancel := <-session.Events()
	stopped := <-session.Events()
	failed := <-session.Events()
	allowErr := session.Allow("b1")

	session.Stop()

	if interruptErr != nil || !strings.Contains(interrupt, `"request":{"subtype":"interrupt"}`) {
		t.Fatalf("interrupt = %v, %s, want the interrupt request", interruptErr, interrupt)
	}

	if cancel.Kind != EventCancel || cancel.Request.ID != "b1" || allowErr == nil {
		t.Fatalf("cancel = %+v, %v, want a cancel event and a forgotten request", cancel, allowErr)
	}

	if stopped.Kind != EventResult || !stopped.Stopped || failed.Kind != EventResult ||
		failed.Stopped || !failed.Failed {
		t.Fatalf("results = %+v, %+v, want a stopped one, then a failed one", stopped, failed)
	}
}
