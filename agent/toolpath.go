package agent

import "encoding/json"

// toolPath is the file a tool call names in its input: Claude's Read, Edit
// and Write use file_path, opencode filePath, pi path. Orqestra uses it to
// know which files a turn edited (capture.go), so it never takes a file
// another process changed meanwhile for the agent's.
func toolPath(input []byte) string {
	var in struct {
		FilePath  string `json:"file_path"`
		FilePath2 string `json:"filePath"`
		Path      string `json:"path"`
		Notebook  string `json:"notebook_path"`
	}
	if json.Unmarshal(input, &in) != nil {
		return ""
	}
	for _, p := range []string{in.FilePath, in.FilePath2, in.Notebook, in.Path} {
		if p != "" {
			return p
		}
	}
	return ""
}
