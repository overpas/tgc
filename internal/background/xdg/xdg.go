package xdg

import "path/filepath"

const (
	ConfigName = "XDG_CONFIG_HOME"
	StateName  = "XDG_STATE_HOME"

	stateFolder = ".local/state"
)

func StateHome(home, stateHome string) string {
	if !filepath.IsAbs(stateHome) {
		return filepath.Join(home, stateFolder)
	}

	return stateHome
}

func Variables(configHome, stateHome string) map[string]string {
	variables := map[string]string{}

	if filepath.IsAbs(configHome) {
		variables[ConfigName] = configHome
	}

	if filepath.IsAbs(stateHome) {
		variables[StateName] = stateHome
	}

	return variables
}
