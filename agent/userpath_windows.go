package agent

import "golang.org/x/sys/windows/registry"

// An app started by an already-running desktop can inherit an old PATH.
// Read newly installed per-user CLI paths once, before starting the UI.
func installedUserPath() string {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	path, _, err := key.GetStringValue("Path")
	if err != nil {
		return ""
	}
	if expanded, err := registry.ExpandString(path); err == nil {
		return expanded
	}
	return path
}
