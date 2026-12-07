package reconcile

import (
	"reflect"
	"testing"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

func TestPickerMarkupChecksTheCurrentChoiceAndPutsTwoModesInARow(t *testing.T) {
	t.Parallel()

	options := owned.SettingState{
		Current: "Auto", ModelLabel: "",
		Choices: []owned.Choice{
			{Key: "default", Label: "Default", Line: "Default: asks", Current: false},
			{Key: "acceptEdits", Label: "Accept edits", Line: "Accept edits: edits", Current: false},
			{Key: "plan", Label: "Plan", Line: "Plan: plans", Current: false},
			{Key: "auto", Label: "Auto", Line: "Auto: decides", Current: true},
		},
	}

	text, rows, keys := pickerMarkup(owned.SettingMode, "3", options)

	wantText := "Mode: Auto\nDefault: asks\nAccept edits: edits\nPlan: plans\nAuto: decides"
	wantRows := [][]bot.Button{
		{{Text: "Default", Data: "m:3:0"}, {Text: "Accept edits", Data: "m:3:1"}},
		{{Text: "Plan", Data: "m:3:2"}, {Text: "✓ Auto", Data: "m:3:3"}},
	}

	if text != wantText || !reflect.DeepEqual(rows, wantRows) ||
		!reflect.DeepEqual(keys, []string{"default", "acceptEdits", "plan", "auto"}) {
		t.Fatalf("picker = %q, %v, %v", text, rows, keys)
	}
}
