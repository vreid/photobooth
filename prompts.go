package main

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
)

//go:embed assets/prompts
var promptsFS embed.FS

const (
	promptPlaceholderRequest    = "{{REQUEST}}"
	promptPlaceholderExpression = "{{EXPRESSION}}"
	promptPlaceholderRefs       = "{{REFS}}"
	promptPlaceholderModifiers  = "{{MODIFIERS}}"
	promptsDirEnv               = "PHOTOBOOTH_PROMPTS_DIR"
)

// promptFragment is one numbered markdown fragment from a prompt directory.
type promptFragment struct {
	name string
	body string
}

// promptSet is the ordered set of markdown fragments that make up each message.
type promptSet struct {
	system []promptFragment
	user   []promptFragment
}

// loadPromptSet reads system/ and user/ prompt fragments. By default they come
// from the embedded assets/prompts directory. Set PHOTOBOOTH_PROMPTS_DIR to a
// directory containing system/ and user/ to override at runtime.
func loadPromptSet(dir string) (promptSet, error) {
	if dir == "" {
		dir = os.Getenv(promptsDirEnv)
	}

	if dir != "" {
		return loadPromptSetFromDir(dir)
	}

	return loadPromptSetFromFS(promptsFS, "assets/prompts")
}

func loadPromptSetFromDir(root string) (promptSet, error) {
	dirFS := os.DirFS(root)

	set, err := loadPromptSetFromFS(dirFS, ".")
	if err != nil {
		return promptSet{}, fmt.Errorf("load %s: %w", root, err)
	}

	return set, nil
}

func loadPromptSetFromFS(fsys fs.FS, root string) (promptSet, error) {
	system, err := loadPromptDir(fsys, path.Join(root, "system"))
	if err != nil {
		return promptSet{}, err
	}

	user, err := loadPromptDir(fsys, path.Join(root, "user"))
	if err != nil {
		return promptSet{}, err
	}

	if len(system) == 0 {
		return promptSet{}, fmt.Errorf("no system prompts found in %s", path.Join(root, "system"))
	}

	if len(user) == 0 {
		return promptSet{}, fmt.Errorf("no user prompts found in %s", path.Join(root, "user"))
	}

	return promptSet{system: system, user: user}, nil
}

func loadPromptDir(fsys fs.FS, dir string) ([]promptFragment, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("read prompt dir %s: %w", dir, err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
			names = append(names, entry.Name())
		}
	}

	sort.Strings(names)

	parts := make([]promptFragment, 0, len(names))
	for _, name := range names {
		data, err := fs.ReadFile(fsys, path.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read prompt %s/%s: %w", dir, name, err)
		}

		body := strings.TrimSpace(string(data))
		if body != "" {
			parts = append(parts, promptFragment{name: name, body: body})
		}
	}

	return parts, nil
}

func renderFragments(parts []promptFragment, vars map[string]string, skipOnMissing string) string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if skipOnMissing != "" && strings.Contains(part.body, skipOnMissing) &&
			strings.TrimSpace(vars[skipOnMissing]) == "" {
			continue
		}

		rendered := part.body
		for key, value := range vars {
			rendered = strings.ReplaceAll(rendered, key, strings.TrimSpace(value))
		}

		rendered = strings.TrimSpace(rendered)
		if rendered != "" {
			out = append(out, rendered)
		}
	}

	return strings.Join(out, "\n\n") + "\n"
}

func renderSystemPrompt(set promptSet, refs []Ref) string {
	var refLines strings.Builder

	for _, ref := range refs {
		def := ""
		if ref.Default {
			def = " [default]"
		}

		fmt.Fprintf(&refLines, "- id=%s%s: %s\n", ref.ID, def, ref.Description)
	}

	return renderFragments(set.system, map[string]string{
		promptPlaceholderRefs: refLines.String(),
	}, "")
}

func renderUserPrompt(set promptSet, request, forcedExpression string, modifiers []modifier) string {
	return renderFragments(set.user, map[string]string{
		promptPlaceholderRequest:    request,
		promptPlaceholderExpression: forcedExpression,
		promptPlaceholderModifiers:  renderModifierBlock(modifiers),
	}, promptPlaceholderExpression)
}
