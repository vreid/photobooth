package main

import (
	"crypto/rand"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path"
	"sort"
	"strings"
)

//go:embed assets/modifiers
var modifiersFS embed.FS

const (
	modifiersDirEnv = "PHOTOBOOTH_MODIFIERS_DIR"
	defaultModMin   = 2
	defaultModMax   = 4
)

// modifier is one numbered markdown fragment from a category directory.
type modifier struct {
	Category string `json:"category"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Body     string `json:"body"`
}

// modifierChosen is the log-friendly shape stored in results and sidecars.
type modifierChosen struct {
	Category string `json:"category"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Body     string `json:"body"`
}

// loadModifierCatalog reads all category directories under assets/modifiers.
// Set PHOTOBOOTH_MODIFIERS_DIR to a directory of category/ subdirectories to
// override the embedded set at runtime.
func loadModifierCatalog(dir string) (map[string][]modifier, error) {
	if dir == "" {
		dir = os.Getenv(modifiersDirEnv)
	}

	if dir != "" {
		return loadModifierCatalogFromFS(os.DirFS(dir), ".")
	}

	return loadModifierCatalogFromFS(modifiersFS, "assets/modifiers")
}

func loadModifierCatalogFromFS(fsys fs.FS, root string) (map[string][]modifier, error) {
	entries, err := fs.ReadDir(fsys, root)
	if err != nil {
		return nil, fmt.Errorf("read modifiers dir %s: %w", root, err)
	}

	catalog := make(map[string][]modifier, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		category := entry.Name()

		items, err := loadModifierCategory(fsys, path.Join(root, category), category)
		if err != nil {
			return nil, err
		}

		if len(items) > 0 {
			catalog[category] = items
		}
	}

	if len(catalog) == 0 {
		return nil, fmt.Errorf("no modifiers found in %s", root)
	}

	return catalog, nil
}

func loadModifierCategory(fsys fs.FS, dir, category string) ([]modifier, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("read modifier category %s: %w", dir, err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
			names = append(names, entry.Name())
		}
	}

	sort.Strings(names)

	items := make([]modifier, 0, len(names))
	for _, fileName := range names {
		data, err := fs.ReadFile(fsys, path.Join(dir, fileName))
		if err != nil {
			return nil, fmt.Errorf("read modifier %s/%s: %w", dir, fileName, err)
		}

		body := strings.TrimSpace(string(data))
		if body == "" {
			continue
		}

		stem := strings.TrimSuffix(fileName, ".md")
		items = append(items, modifier{
			Category: category,
			ID:       stem,
			Name:     stem,
			Body:     body,
		})
	}

	return items, nil
}

// pickRandomModifiers picks between min and max distinct categories
// (inclusive) and one modifier from each chosen category.
func pickRandomModifiers(catalog map[string][]modifier, minCount, maxCount int) ([]modifier, error) {
	categories := make([]string, 0, len(catalog))
	for category, items := range catalog {
		if len(items) > 0 {
			categories = append(categories, category)
		}
	}

	sort.Strings(categories)

	if len(categories) == 0 {
		return nil, errors.New("modifier catalog is empty")
	}

	if minCount < 0 {
		minCount = 0
	}

	if maxCount < minCount {
		maxCount = minCount
	}

	if minCount > len(categories) {
		minCount = len(categories)
	}

	if maxCount > len(categories) {
		maxCount = len(categories)
	}

	count := minCount
	if maxCount > minCount {
		span, err := randInt(maxCount - minCount + 1)
		if err != nil {
			return nil, err
		}

		count = minCount + span
	}

	sampled := sampleStrings(categories, count)

	chosen := make([]modifier, 0, len(sampled))
	for _, category := range sampled {
		items := catalog[category]

		idx, err := randInt(len(items))
		if err != nil {
			return nil, err
		}

		chosen = append(chosen, items[idx])
	}

	return chosen, nil
}

func sampleStrings(items []string, count int) []string {
	pool := append([]string(nil), items...)

	out := make([]string, 0, count)
	for len(out) < count && len(pool) > 0 {
		idx, err := randInt(len(pool))
		if err != nil {
			idx = 0
		}

		out = append(out, pool[idx])
		pool = append(pool[:idx], pool[idx+1:]...)
	}

	return out
}

func randInt(maxVal int) (int, error) {
	if maxVal <= 1 {
		return 0, nil
	}

	n, err := rand.Int(rand.Reader, big.NewInt(int64(maxVal)))
	if err != nil {
		return 0, fmt.Errorf("crypto rand: %w", err)
	}

	return int(n.Int64()), nil
}

func chosenModifiers(items []modifier) []modifierChosen {
	out := make([]modifierChosen, 0, len(items))
	for _, item := range items {
		out = append(out, modifierChosen(item))
	}

	return out
}

func renderModifierBlock(items []modifier) string {
	if len(items) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("## Random modifiers for this shot\n")
	b.WriteString("Apply these modifiers naturally, in addition to the request. ")
	b.WriteString("If a modifier conflicts with the request, skip or soften that modifier. ")
	b.WriteString("Keep the identity rules absolute.\n")

	for _, item := range items {
		fmt.Fprintf(&b, "- [%s/%s] %s\n", item.Category, item.ID, item.Body)
	}

	return strings.TrimSpace(b.String())
}
