package main

import (
	"fmt"
	"sync"
)

// Interface language: English or Indonesian.
//
// Indonesian is the source language: every user-visible literal is written
// in Indonesian and wrapped in T (or Tf for a fmt format), and that literal
// is the key into the English dictionary (i18n_en*.go). Keeping the
// Indonesian text in place keeps the code readable and every test that
// looks for Indonesian text valid. TestEveryTextHasEnglish fails when a
// wrapped literal has no English entry, or an entry is no longer used.
//
// What is not wrapped: text sent to agents (prompts, the harness), values
// stored or compared as identifiers, and messages that come from outside
// (agent CLIs, the sync server).

const (
	langID = "id"
	langEN = "en"
)

// defaultLang is the language until one is chosen in Settings. The tests
// run in Indonesian, the source language (TestMain).
var defaultLang = langEN

var (
	langMu  sync.RWMutex
	curLang = langEN
	en      = map[string]string{}
)

// addEN registers English for Indonesian source strings; each
// i18n_en*.go file calls it from init.
func addEN(m map[string]string) {
	for k, v := range m {
		en[k] = v
	}
}

func setLang(l string) {
	if !validLang(l) {
		l = defaultLang
	}
	langMu.Lock()
	curLang = l
	langMu.Unlock()
}

func lang() string {
	langMu.RLock()
	defer langMu.RUnlock()
	return curLang
}

// T is s in the interface language; s is the Indonesian source text.
func T(s string) string {
	if lang() == langEN {
		if v, ok := en[s]; ok {
			return v
		}
	}
	return s
}

// Tf formats args with the translated format string.
func Tf(format string, args ...any) string {
	return fmt.Sprintf(T(format), args...)
}

// N marks s as a source string translated later, where it is shown
// (T(label)); it returns s unchanged so it can still be compared.
func N(s string) string { return s }

func validLang(l string) bool { return l == langID || l == langEN }
