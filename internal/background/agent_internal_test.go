//go:build darwin

package background

import (
	"maps"
	"os"
	"strings"
	"testing"
)

const (
	binPath = "/usr/bin"
	pathKey = "PATH"
	langUTF = "en_US.UTF-8"
	tgcPath = "/opt/tgc/tgc"
)

func TestRenderWritesEachKeyOfTheAgentFile(t *testing.T) {
	t.Parallel()

	agent := Agent{Program: tgcPath, Environment: map[string]string{pathKey: binPath}}

	text := string(render(agent, LogPath("/Users/me")))

	for _, want := range []string{
		"<key>Label</key>\n<string>" + label + "</string>",
		"<key>ProgramArguments</key>\n<array>\n<string>/opt/tgc/tgc</string>",
		"<key>RunAtLoad</key>\n<true/>",
		"<key>KeepAlive</key>\n<dict>\n<key>SuccessfulExit</key>\n<false/>",
		"<key>ThrottleInterval</key>\n<integer>5</integer>",
		"<key>ExitTimeOut</key>\n<integer>30</integer>",
		"<key>StandardOutPath</key>\n<string>/Users/me/Library/Logs/tgc/tgc.log</string>",
		"<key>StandardErrorPath</key>\n<string>/Users/me/Library/Logs/tgc/tgc.log</string>",
		"<key>EnvironmentVariables</key>\n<dict>\n<key>PATH</key>\n<string>/usr/bin</string>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("render() = %s\nwant it to hold %q", text, want)
		}
	}
}

func TestRenderEscapesValuesAndParseReadsThemBack(t *testing.T) {
	t.Parallel()

	environment := map[string]string{
		pathKey:        "/a b/<bin>:/c&d",
		"LANG":         langUTF,
		"TGC_API_ID":   "12345",
		"TGC_API_HASH": `a"b'c`,
	}
	agent := Agent{Program: "/Users/me/dev & test/tgc", Environment: environment}

	text := string(render(agent, LogPath("/Users/me")))
	got, err := parse([]byte(text))

	if strings.Contains(text, "<bin>") || strings.Contains(text, "dev & test") {
		t.Fatalf("render() = %s\nwant the special characters escaped", text)
	}

	if err != nil || got.Program != "/Users/me/dev & test/tgc" ||
		!maps.Equal(got.Environment, agent.Environment) {
		t.Fatalf("parse() = %+v, %v, want the agent that Render wrote", got, err)
	}
}

func TestParseRefusesWhatIsNoAgentFile(t *testing.T) {
	t.Parallel()

	_, noProgramErr := parse([]byte("<plist><dict><key>Label</key><string>x</string></dict></plist>"))
	_, brokenErr := parse([]byte("<plist><dict><key>Label"))
	_, emptyErr := parse(nil)

	if noProgramErr == nil || brokenErr == nil || emptyErr == nil {
		t.Fatalf("parse() errors = %v, %v, %v, want an error for each", noProgramErr, brokenErr, emptyErr)
	}
}

func TestInstallWritesAnAgentFileOnlyTheOwnerReads(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	agent := Agent{Program: tgcPath, Environment: map[string]string{pathKey: binPath}}

	installErr := Install(t.Context(), home, agent)

	info, statErr := os.Stat(plistPath(home))
	logInfo, logErr := os.Stat(LogPath(home))
	got, found, readErr := Read(t.Context(), home)

	if installErr != nil || statErr != nil || logErr != nil || readErr != nil {
		t.Fatalf("Install() = %v, %v, %v, %v", installErr, statErr, logErr, readErr)
	}

	if info.Mode().Perm() != 0o600 || logInfo.Mode().Perm() != 0o600 {
		t.Fatalf("modes = %v, %v, want 0600 for the agent file and the log", info.Mode(), logInfo.Mode())
	}

	if !found || got.Program != tgcPath || got.Environment[pathKey] != binPath {
		t.Fatalf("Read() = %+v, %v, want the program and the environment", got, found)
	}
}

func TestRemoveDeletesTheAgentFileAndNeedsNoFile(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	installErr := Install(t.Context(), home, Agent{Program: tgcPath, Environment: map[string]string{}})

	firstErr := Remove(t.Context(), home)
	secondErr := Remove(t.Context(), home)

	_, found, readErr := Read(t.Context(), home)

	if installErr != nil || firstErr != nil || secondErr != nil || readErr != nil || found {
		t.Fatalf("Remove() = %v, %v, found %v, want no file and no error", firstErr, secondErr, found)
	}
}

func TestRenderAddsTheMarkerForEveryAgentAndParseDropsIt(t *testing.T) {
	t.Parallel()

	environment := map[string]string{pathKey: binPath, "LANG": langUTF}
	withValues := Agent{Program: tgcPath, Environment: environment}
	bare := Agent{Program: tgcPath, Environment: nil}
	marker := "<key>" + markerName + "</key>\n<string>1</string>"

	valuesText := string(render(withValues, LogPath("/Users/me")))
	bareText := string(render(bare, LogPath("/Users/me")))
	got, err := parse([]byte(valuesText))

	if !strings.Contains(valuesText, marker) || !strings.Contains(bareText, marker) {
		t.Fatalf("render() = %s, %s, want the marker in each", valuesText, bareText)
	}

	if err != nil || !maps.Equal(got.Environment, environment) || len(environment) != 2 {
		t.Fatalf("parse() = %v, %v, caller = %v, want only the values of the caller",
			got.Environment, err, environment)
	}
}
