package main

import "testing"

func TestPlainLabel(t *testing.T) {
	for from, want := range map[string]string{
		"IsoMedia File Produced by Google, 5-11-2011 - AAC - Stereo - Default": "AAC - Stereo - Default",
		"SoundHandler - English - AAC - Stereo":                                "English - AAC - Stereo",
		"English - AAC - Stereo":                                               "English - AAC - Stereo",
		"Sound of the director - English":                                      "Sound of the director - English",
		"SoundHandler":                                                         "SoundHandler",
	} {
		if got := plainLabel(from); got != want {
			t.Errorf("%q became %q", from, got)
		}
	}
}
