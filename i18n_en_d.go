package main

// English for the session view: chat (chat.go, view.go, app.go), tool
// permissions (permissions.go, approvals.go), the model picker
// (modelpicker.go) and knowledge capture (capture.go, capture_git.go).
func init() {
	addEN(map[string]string{
		// chat status (ch.status stays Indonesian; statusLabel shows it)
		"Siap":               "Ready",
		"Gagal":              "Failed",
		"Dihentikan":         "Stopped",
		"Terputus":           "Interrupted",
		" sedang bekerja…":   " is working…",
		"%s sedang bekerja…": "%s is working…",
		"Menunggu izin: ":    "Waiting for approval: ",
		"Menunggu izin: %s":  "Waiting for approval: %s",
		"Sedang jalan di %s": "Running on %s",

		// chat
		"Folder kerja tidak ada: %s": "Working folder does not exist: %s",
		"Izin ditolak: %s":           "Permission denied: %s",
		"%s gagal":                   "%s failed",
		"%s gagal · %s":              "%s failed · %s",
		"%s selesai":                 "%s finished",
		"%s selesai · %s":            "%s finished · %s",
		"%d giliran · pemakaian tidak dilaporkan agent": "%d turns · usage not reported by the agent",
		"%d giliran · in %s · out %s · cache %s":        "%d turns · in %s · out %s · cache %s",
		"baru saja":              "just now",
		"%dj":                    "%dh",
		"Dihentikan saat keluar": "Stopped on quit",

		// session view
		"sesi baru":        "new session",
		"Hapus sesi…":      "Delete session…",
		"Menunggu izin":    "Waiting for approval",
		"Mau kerjain apa?": "What are we working on?",
		"Agent jalan di folder itu dalam mode non-interaktif. Enter kirim, Shift+Enter baris baru.": "The agent runs in that folder in non-interactive mode. Enter sends, Shift+Enter adds a line.",
		"antre · terkirim setelah giliran ini":                                                      "queued · sent after this turn",
		"Pesan":                                                                                     "Message",
		"Tanya atau suruh %s… (⌘V atau seret file untuk melampirkan gambar)": "Ask or tell %s… (⌘V or drop files to attach images)",
		"Menyimpan chat…":                             "Saving chats…",
		"Kirim · masuk ke giliran yang sedang jalan":  "Send · goes into the running turn",
		"Kirim · antre, terkirim setelah giliran ini": "Send · queued, sent after this turn",
		"Kirim":    "Send",
		"Hentikan": "Stop",

		// tool permissions
		"IZIN TOOL": "TOOL PERMISSIONS",
		"%s menjalankan read, bash, edit, write tanpa minta izin.":                    "%s runs read, bash, edit and write without asking.",
		"lewat ACP · tool yang perlu izin menurut aturan %s ditanyakan di sini dulu.": "via ACP · tools that need approval under %s's rules are asked here first.",
		"Manual":              "Manual",
		"Edit otomatis":       "Auto edits",
		"Edit + perintah dev": "Edits + dev commands",
		"Auto":                "Auto",
		"manual · setiap tool yang perlu izin ditanyakan di sini dulu.":                                                               "manual · every tool that needs approval is asked here first.",
		"acceptEdits + %d perintah build/test/lint/git-baca jalan otomatis (settings.json: claude_dev_commands); sisanya ditanyakan.": "acceptEdits + %d build/test/lint/git-read commands run automatically (settings.json: claude_dev_commands); the rest are asked.",
		"acceptEdits · edit file jalan otomatis; perintah ditanyakan dulu.":                                                           "acceptEdits · file edits run automatically; commands are asked first.",
		"auto · classifier Claude memutuskan; perintah yang kamu minta langsung dijalankan, termasuk push dan deploy.":                "auto · Claude's classifier decides; commands you ask for run right away, including push and deploy.",
		"Konfigurasi": "Config",
		"Tanpa --auto · ikuti aturan izin opencode; bukan mode read-only.": "Without --auto · follows opencode's permission rules; not a read-only mode.",
		"--auto · setujui permintaan izin otomatis, kecuali aturan deny.":  "--auto · approves permission requests automatically, except deny rules.",

		// approvals
		"Permintaan izin %s":             "Approval request %s",
		"%s minta izin · %s":             "%s asks for approval · %s",
		"Tolak":                          "Deny",
		"Izinkan terus di chat ini":      "Always allow in this chat",
		"Tanpa tanya lagi di chat ini: ": "Without asking again in this chat: ",
		"Izinkan":                        "Allow",

		// model picker
		"Bawaan":                           "Default",
		"bawaan":                           "default",
		"Model: ":                          "Model: ",
		"Cari model":                       "Search models",
		"Cari model…":                      "Search models…",
		"daftar model gagal":               "model list failed",
		"Tidak ada model yang cocok":       "No matching models",
		"Ketik untuk mencari semua model.": "Type to search all models.",
		"terakhir":                         "recent",

		// knowledge capture
		"Buang": "Discard",
		"Tutup": "Close",
	})
}
