package owned

import (
	"io"
	"slices"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

func TestSessionListsTheCommandsOfTheStartAnswerThenOfTheChange(t *testing.T) {
	t.Parallel()

	start, parseErr := wire.Parse([]byte(`{"commands":[` +
		`{"name":"deploy","description":"Long","menuDescription":"Ship (project)",` +
		`"descriptionEnding":" (project)","source":"project"},` +
		`{"name":"acme:greet","description":"Greets"},` +
		`{"name":"compact","description":"Compacts","builtin":true},` +
		`{"name":"__internal","description":"x"},` +
		`{"name":"workflow-launch-exec","description":"x","builtin":true}]}`))
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		_, _ = io.Copy(io.Discard, stdinReader)
		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	defer session.Stop()

	session.loadStart(start)

	first := session.Commands()

	_, _ = io.WriteString(stdoutWriter, `{"type":"system","subtype":"commands_changed",`+
		`"commands":[{"name":"plugin:acme:mm:ask (MCP)","description":"Asks"}]}`+"\n")

	var second []Command

	for range 500 {
		second = session.Commands()
		if len(second) == 1 {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	wantFirst := []Command{
		{Name: "deploy", Description: "Ship", Origin: OriginOwner},
		{Name: "acme:greet", Description: "Greets", Origin: OriginPlugin},
		{Name: "compact", Description: "Compacts", Origin: OriginAgent},
	}
	wantSecond := []Command{
		{Name: "plugin:acme:mm:ask (MCP)", Description: "Asks", Origin: OriginPlugin},
	}

	if parseErr != nil || !slices.Equal(first, wantFirst) || !slices.Equal(second, wantSecond) {
		t.Fatalf("commands = %+v then %+v, %v", first, second, parseErr)
	}
}

func TestSessionReportsTheNewIDOfAClearBeforeItsResult(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		_, _ = io.Copy(io.Discard, stdinReader)
		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"old", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	defer session.Stop()

	_, _ = io.WriteString(stdoutWriter,
		`{"type":"conversation_reset","session_id":"old","new_conversation_id":"other"}`+"\n"+
			`{"type":"result","result":"","session_id":"new"}`+"\n")

	cleared := <-session.Events()
	result := <-session.Events()

	if cleared.Kind != EventCleared || cleared.Text != "new" || result.Kind != EventResult ||
		session.ID() != "new" {
		t.Fatalf("events = %+v then %+v, id %q", cleared, result, session.ID())
	}
}
