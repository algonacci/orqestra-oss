package main

// English for Sistem → Agent & model (agentprefs.go) and the two-column
// model picker (modelpicker.go).
func init() {
	addEN(map[string]string{
		"AGENT":         "AGENT",
		"Agent %s":      "Agent %s",
		"Agent & model": "Agents & models",
		"Agent bawaan":  "Default agent",
		"Agent yang muncul di pemilih model, agent dan model untuk sesi baru, dan model favorit.": "Which agents the model picker shows, the agent and model a new session starts with, and favorite models.",
		"Atur agent & model…": "Manage agents & models…",
		"BAWAAN":              "DEFAULT",
		"Bawaan agent":        "Agent default",
		"Belum ada. Tandai ★ di pemilih model.": "None yet. Star ★ one in the model picker.",
		"Cari model %s…":                        "Search %s models…",
		"FAVORIT":                               "FAVORITES",
		"Favorit":                               "Favorites",
		"Favoritkan ":                           "Add to favorites ",
		"Hapus favorit ":                        "Remove from favorites ",
		"Ikuti sesi yang sedang dibuka":         "Same as the open session",
		"Ketik untuk mencari %d model lain.":    "Type to search %d more models.",
		"Model awal sesi baru adalah model bawaan agent-nya, diatur per agent di bawah.": "A new session starts on its agent's default model, set per agent below.",
		"Model bawaan %s":               "%s default model",
		"Model bawaan":                  "Default model",
		"SESI BARU":                     "NEW SESSIONS",
		"Tampil di pemilih":             "Show in picker",
		"Tampilkan %s di pemilih":       "Show %s in the picker",
		"bawaan sesi baru":              "new-session default",
		"memuat…":                       "loading…",
		"terpasang":                     "installed",
		"tidak terpasang di device ini": "not installed on this device",
		"tidak terpasang":               "not installed",

		// session rename (view.go)
		"Ganti nama…": "Rename…",
		"Nama sesi":   "Session name",

		// new session from a domain page (domain.go)
		"Sesi baru di domain ini": "New session in this domain",
		"Mulai dengan \"Sesi baru di domain ini\", atau centang domain ini di Inspector sebuah sesi.": "Start one with \"New session in this domain\", or tick this domain in a session's Inspector.",
	})
}
