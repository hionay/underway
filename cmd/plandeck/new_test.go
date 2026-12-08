package main

import "testing"

func TestRepoFromURL(t *testing.T) {
	for url, want := range map[string]string{
		"git@github.com:o/r.git\n":   "o/r",
		"https://github.com/o/r/":    "o/r",
		"https://github.com/o/r.git": "o/r",
		"https://gitlab.com/o/r":     "",
		"":                           "",
	} {
		if got := repoFromURL(url); got != want {
			t.Errorf("repoFromURL(%q) = %q, want %q", url, got, want)
		}
	}
}
