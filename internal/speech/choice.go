package speech

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/overpas/tgc/internal/store"
)

const choiceFile = "choice.json"

type Choice struct {
	Asked bool `json:"asked"`
	On    bool `json:"on"`
}

func (t *Engine) Choice() (Choice, error) {
	data, err := os.ReadFile(filepath.Join(t.folder, choiceFile))
	if errors.Is(err, os.ErrNotExist) {
		return Choice{Asked: false, On: false}, nil
	}

	if err != nil {
		return Choice{}, fmt.Errorf("read the choice about voice messages: %w", err)
	}

	var choice Choice

	err = json.Unmarshal(data, &choice)
	if err != nil {
		return Choice{}, fmt.Errorf("parse the choice about voice messages: %w", err)
	}

	return choice, nil
}

func (t *Engine) SaveChoice(on bool) error {
	data, err := json.Marshal(Choice{Asked: true, On: on})
	if err != nil {
		return fmt.Errorf("encode the choice about voice messages: %w", err)
	}

	err = os.MkdirAll(t.folder, folderMode)
	if err != nil {
		return fmt.Errorf("make the folder for voice messages: %w", err)
	}

	err = store.WriteFileAtomic(filepath.Join(t.folder, choiceFile), data, fileMode)
	if err != nil {
		return fmt.Errorf("save the choice about voice messages: %w", err)
	}

	return nil
}

func (t *Engine) On() bool {
	choice, err := t.Choice()

	return err == nil && choice.On
}
