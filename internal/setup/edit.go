package setup

import (
	"fmt"
	"path/filepath"
)

func (c Config) claudeFile() (path, kind string) {
	return filepath.Join(c.ClaudeDir, "settings.json"), "claude"
}

func (c Config) codexFile() (path, kind string) {
	return filepath.Join(c.CodexDir, "AGENTS.md"), "codex"
}

func (c Config) plistFile() (path, kind string) {
	return c.plistPath(), "launchd"
}

// mark returns nil for a kind that this himem does not know.
func (c Config) mark(kind string) mark {
	switch kind {
	case "claude":
		return hooks{}
	case "codex":
		return codexMark
	case "zsh":
		return zshMark
	case "launchd":
		return whole{c.plist()}
	}
	return nil
}

// edit is a change that install would make to a file outside ~/.himem.
type edit struct {
	file     edited // how the record will describe the file
	from, to content
}

// plan returns nil when the file is right already, and a leave when it is the person's to correct.
func (c Config) plan(rec record, path, kind string) (*edit, error) {
	mark := c.mark(kind)
	from, err := read(path)
	if err != nil {
		return nil, err
	}
	text := from.text
	if !from.exists {
		text = mark.blank()
	}
	file := edited{Path: path, Kind: kind}
	if known := rec.file(path); known != nil {
		file = *known
	}
	// A file without an entry is not the one himem made, whatever the record says.
	file.Created = !from.exists || file.Created && mark.has(from.text)
	after, added, err := mark.add(text, file.Versions)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if after == text {
		return nil, nil
	}
	if from.exists {
		if err := editable(path); err != nil {
			return nil, err
		}
	}
	file.learn(added)
	return &edit{file, from, content{exists: true, text: after}}, nil
}
