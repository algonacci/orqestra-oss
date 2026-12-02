package main

// English for i18n.go: the language setting, navigation (route.go) and the
// window shell (shell.go).
func init() {
	addEN(map[string]string{
		// settings
		"Bahasa":    "Language",
		"Indonesia": "Indonesia",
		"English":   "English",
		"Tema":      "Theme",

		// rooms and pages (route.go)
		"Beranda":            "Home",
		"Agent":              "Agents",
		"Operasi":            "Operations",
		"Pekerjaan":          "Work",
		"Pengetahuan":        "Knowledge",
		"Sistem":             "System",
		"DOMAIN":             "DOMAINS",
		"PAPAN":              "BOARDS",
		"Quick Launch":       "Quick Launch",
		"Command Center":     "Command Center",
		"Inbox":              "Inbox",
		"Pekerjaan saya":     "My work",
		"Sesi":               "Sessions",
		"Run":                "Runs",
		"Project":            "Projects",
		"Task":               "Tasks",
		"Kalender":           "Calendar",
		"Workflow":           "Workflows",
		"Knowledge":          "Knowledge base",
		"Pengaturan":         "Settings",
		"Entitas":            "Entities",
		"Domain operasional": "Operational domains",
		"Domain":             "Domain",
		"Papan":              "Board",

		// title bar
		"Navigasi":                              "Navigation",
		"Kembali":                               "Back",
		"Maju":                                  "Forward",
		"Cari dan perintah":                     "Search and commands",
		"Cari atau jalankan…":                   "Search or run…",
		"Inbox, %d menunggu":                    "Inbox, %d waiting",
		"Panel konteks":                         "Context panel",
		"Semua entitas":                         "All entities",
		"Cakupan entitas: ":                     "Entity scope: ",
		"Saring semua tampilan ke satu entitas": "Filter every view to one entity",
		"Cakupan ":                              "Scope ",
		"Belum ada entitas. Tambahkan Contoso, Northwind, atau entitas lain di Sistem → Entitas.": "No entities yet. Add one in System → Entities.",
		"Kelola entitas":  "Manage entities",
		"Kelola entitas…": "Manage entities…",

		// sidebar
		"Sesi baru":               "New session",
		"Semua domain diarsipkan": "All domains are archived",
		"PERLU IZIN":              "NEEDS APPROVAL",
		"SEDANG JALAN":            "RUNNING",
		"SESI":                    "SESSIONS",
		"Belum ada sesi untuk ":   "No sessions yet for ",
		"Hubungkan sesi ke entitas ini lewat Inspector (%s).": "Link a session to this entity in the Inspector (%s).",

		// status bar
		"Coba simpan lagi":        "Try saving again",
		"%d agent jalan":          "%d agents running",
		"tidak ada agent jalan":   "no agents running",
		"hari ini $%.2f · %d run": "today $%.2f · %d runs",

		// settings: data
		"PENYIMPANAN": "STORAGE",
		"Semua data tinggal di file ini, di mesin ini. Cadangkan file itu untuk memindahkannya.": "All data lives in this file, on this machine. Back it up to move it.",

		// board: draft for the agent that edits a board (board.go)
		"Papan %q di project %s dibuat oleh perintah di %s (boards, id %q):\n\n    %s\n\n" +
			"Perintah itu mencetak satu dokumen orq-panel JSON ke stdout; Orqestra menjalankannya dan menggambar hasilnya. " +
			"Angka harus dari query baca-saja, bukan karangan. Setelah mengubah, jalankan perintahnya dan cek JSON-nya valid.\n\nYang ingin saya ubah: ": "Board %q in project %s is made by a command in %s (boards, id %q):\n\n    %s\n\n" +
			"The command prints one orq-panel JSON document on stdout; Orqestra runs it and draws the result. " +
			"Numbers must come from a read-only query, never made up. After a change, run the command and check its JSON is valid.\n\nWhat I want to change: ",

		// command palette
		"Cari perintah":                 "Search commands",
		"Tidak ada perintah yang cocok": "No matching commands",
		"Aksi":                          "Actions",

		// context panel
		"Tutup panel agent":            "Close agent panel",
		"Tanya agent":                  "Ask an agent",
		"Buka sesi agent di panel ini": "Open an agent session in this panel",
		"Buka di Sesi":                 "Open in Sessions",
		"Buka penuh":                   "Open full",
	})
}
