package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	dirMode           = 0o750
	fileMode          = 0o600
	promptTemperature = 0.7
	promptMaxTokens   = 8192
	promptTimeout     = 240 * time.Second
	maxSlugLen        = 32
	defaultEffort     = "max"
)

type result struct {
	Request      string           `json:"request"`
	Prompt       string           `json:"prompt"`
	Expression   string           `json:"expression"`
	AspectRatio  string           `json:"aspect_ratio"`
	Refs         []string         `json:"refs"`
	ImageModel   string           `json:"image_model"`
	PromptModel  string           `json:"prompt_model"`
	ImagePath    string           `json:"image_path,omitempty"`
	ImagePaths   []string         `json:"image_paths,omitempty"`
	CostUSD      float64          `json:"cost_usd,omitempty"`
	DryRun       bool             `json:"dry_run,omitempty"`
	RequestID    string           `json:"request_id,omitempty"`
	PromptTokens int              `json:"prompt_tokens,omitempty"`
	Effort       string           `json:"effort,omitempty"`
	Provider     string           `json:"provider,omitempty"`
	Modifiers    []modifierChosen `json:"modifiers,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model           string        `json:"model"`
	Messages        []chatMessage `json:"messages"`
	Temperature     float64       `json:"temperature"`
	MaxTokens       int           `json:"max_tokens"`
	ReasoningEffort string        `json:"reasoning_effort,omitempty"`
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Usage struct {
		TotalTokens int `json:"total_tokens"`
	} `json:"usage"`
}

type imageRequest struct {
	Model               string           `json:"model"`
	Prompt              string           `json:"prompt"`
	Resolution          string           `json:"resolution"`
	AspectRatio         string           `json:"aspect_ratio,omitempty"`
	NImages             int              `json:"nImages,omitempty"`
	N                   int              `json:"n,omitempty"`
	ShowExplicitContent bool             `json:"showExplicitContent,omitempty"`
	ImageDataURLs       []string         `json:"imageDataUrls,omitempty"`
	InputReferences     []inputReference `json:"input_references,omitempty"`
}

type inputReference struct {
	Type     string        `json:"type"`
	ImageURL inputImageURL `json:"image_url"`
}

type inputImageURL struct {
	URL string `json:"url"`
}

type openRouterResponse struct {
	Created int `json:"created"`
	Data    []struct {
		B64JSON   string `json:"b64_json"`
		MediaType string `json:"media_type"`
	} `json:"data"`
	Usage struct {
		Cost float64 `json:"cost"`
	} `json:"usage"`
}

type imageResponse struct {
	Created int `json:"created"`
	Data    []struct {
		B64JSON string `json:"b64_json"`
	} `json:"data"`
	Cost         float64 `json:"cost"`
	RequestID    string  `json:"requestId"`
	RemainingBal float64 `json:"remainingBalance"`
}

func execute(opts options) (result, error) {
	refsAll, err := loadRefs()
	if err != nil {
		return result{}, err
	}

	refs, err := selectRefs(refsAll, opts.ref)
	if err != nil {
		return result{}, err
	}

	expression := strings.TrimSpace(opts.expression)
	if opts.randomExpression {
		expression = pickRandomExpression()
	}

	provider, key, chatKey, err := resolveProviderKeys(opts.provider)
	if err != nil {
		return result{}, err
	}

	prompts, err := loadPromptSet(opts.promptsDir)
	if err != nil {
		return result{}, err
	}

	effort := effortOrDefault(opts.effort)

	modifiers, err := resolveModifiers(opts)
	if err != nil {
		return result{}, err
	}

	plan, err := writePrompt(chatKey, opts.request, expression, refsAll, prompts, effort, modifiers)
	if err != nil {
		return result{}, err
	}

	ratio, finalExpression := resolveRatioAndExpression(opts, plan, expression)
	if !strings.Contains(strings.ToLower(plan.Prompt), strings.ToLower(finalExpression)) {
		plan.Prompt += " Expression: " + finalExpression + "."
	}

	selected, err := selectPlanRefs(refsAll, refs, plan)
	if err != nil {
		return result{}, err
	}

	res := result{
		Request:     opts.request,
		Prompt:      plan.Prompt,
		Expression:  finalExpression,
		AspectRatio: ratio,
		Refs:        refNames(selected),
		ImageModel:  imageModelFor(provider),
		PromptModel: chatModel,
		Effort:      effort,
		Provider:    provider,
		Modifiers:   chosenModifiers(modifiers),
		DryRun:      opts.dryRun,
	}
	if opts.dryRun {
		return res, nil
	}

	if err := generateImages(opts, key, selected, plan.Prompt, ratio, &res); err != nil {
		return result{}, err
	}

	return res, nil
}

func resolveRatioAndExpression(opts options, plan promptPlan, expression string) (string, string) {
	ratio := ratioOrDefault(opts.ratio)
	if opts.ratio == "" {
		ratio = plan.Aspect
	}

	if expression == "" {
		expression = plan.Expression
	}

	if expression == "" {
		expression = pickRandomExpression()
	}

	return ratio, expression
}

func generateImages(opts options, key string, refs []Ref, prompt, ratio string, res *result) error {
	provider := providerOrDefault(opts.provider)
	if provider == providerOpenRouter {
		return generateImagesOpenRouter(opts, key, refs, prompt, ratio, res)
	}

	payload, err := buildImagePayload(opts.n, prompt, ratio, refs)
	if err != nil {
		return err
	}

	var resp imageResponse

	url := nanoGPTBase() + "/api/v1/images/generations"
	if err := postJSON(url, key, payload, &resp, 0, false); err != nil {
		return err
	}

	if len(resp.Data) == 0 {
		return errors.New("image API returned no images")
	}

	if err := os.MkdirAll(opts.outDir, dirMode); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	base := opts.name
	if base == "" {
		base = defaultBaseName(opts.request)
	}

	paths, err := saveImages(opts, base, resp.Data)
	if err != nil {
		return err
	}

	res.ImagePath = paths[0]
	res.ImagePaths = paths
	res.CostUSD = resp.Cost
	res.RequestID = resp.RequestID

	return writeSidecar(opts, base, res)
}

func generateImagesOpenRouter(opts options, key string, refs []Ref, prompt, ratio string, res *result) error {
	if opts.n > 1 {
		return errors.New("openrouter Seedream 5.0 Pro returns one image per request; use --n 1")
	}

	payload, err := buildOpenRouterImagePayload(prompt, ratio, refs)
	if err != nil {
		return err
	}

	var resp openRouterResponse

	url := apiBase(providerOpenRouter) + "/v1/images"
	if err := postJSON(url, key, payload, &resp, 0, true); err != nil {
		return err
	}

	if len(resp.Data) == 0 {
		return errors.New("openrouter image API returned no images")
	}

	data := make([]struct {
		B64JSON string `json:"b64_json"`
	}, len(resp.Data))
	for i, item := range resp.Data {
		data[i].B64JSON = item.B64JSON
	}

	if err := os.MkdirAll(opts.outDir, dirMode); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	base := opts.name
	if base == "" {
		base = defaultBaseName(opts.request)
	}

	paths, err := saveImages(opts, base, data)
	if err != nil {
		return err
	}

	res.ImagePath = paths[0]
	res.ImagePaths = paths
	res.CostUSD = resp.Usage.Cost

	return writeSidecar(opts, base, res)
}

func buildOpenRouterImagePayload(prompt, ratio string, refs []Ref) (imageRequest, error) {
	references := make([]inputReference, 0, len(refs))
	for _, ref := range refs {
		u, err := dataURL(ref)
		if err != nil {
			return imageRequest{}, err
		}

		references = append(references, inputReference{
			Type:     "image_url",
			ImageURL: inputImageURL{URL: u},
		})
	}

	return imageRequest{
		Model:           imageModelFor(providerOpenRouter),
		Prompt:          prompt,
		Resolution:      "2K",
		AspectRatio:     ratio,
		N:               1,
		InputReferences: references,
	}, nil
}

func saveImages(opts options, base string, data []struct {
	B64JSON string `json:"b64_json"`
},
) ([]string, error) {
	paths := make([]string, 0, len(data))
	for i, item := range data {
		raw, err := base64.StdEncoding.DecodeString(item.B64JSON)
		if err != nil {
			return nil, fmt.Errorf("decode image %d: %w", i, err)
		}

		name := base
		if len(data) > 1 {
			name = fmt.Sprintf("%s-%d", base, i+1)
		}

		outPath := filepath.Join(opts.outDir, name+extForBytes(raw))
		if err := os.WriteFile(outPath, raw, fileMode); err != nil {
			return nil, fmt.Errorf("write image %s: %w", outPath, err)
		}

		paths = append(paths, outPath)
	}

	return paths, nil
}

func selectPlanRefs(all, current []Ref, plan promptPlan) ([]Ref, error) {
	if len(plan.Refs) == 0 {
		return current, nil
	}

	byID := map[string]Ref{}
	for _, ref := range all {
		byID[ref.ID] = ref
	}

	out := make([]Ref, 0, len(plan.Refs))
	for _, id := range plan.Refs {
		ref, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("prompt model chose unknown ref %q", id)
		}

		out = append(out, ref)
	}

	return out, nil
}

func buildImagePayload(n int, prompt, ratio string, refs []Ref) (imageRequest, error) {
	urls := make([]string, 0, len(refs))
	for _, ref := range refs {
		u, err := dataURL(ref)
		if err != nil {
			return imageRequest{}, err
		}

		urls = append(urls, u)
	}

	return imageRequest{
		Model:               imageModel,
		Prompt:              prompt,
		Resolution:          ratio,
		NImages:             n,
		ShowExplicitContent: true,
		ImageDataURLs:       urls,
	}, nil
}

func refNames(refs []Ref) []string {
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, ref.ID)
	}

	return names
}

func writePrompt(
	key, request, expression string,
	refs []Ref,
	prompts promptSet,
	effort string,
	modifiers []modifier,
) (promptPlan, error) {
	req := chatRequest{
		Model: chatModel,
		Messages: []chatMessage{
			{Role: "system", Content: renderSystemPrompt(prompts, refs)},
			{Role: "user", Content: renderUserPrompt(prompts, request, expression, modifiers)},
		},
		Temperature:     promptTemperature,
		MaxTokens:       promptMaxTokens,
		ReasoningEffort: effort,
	}

	var resp chatResponse

	url := nanoGPTBase() + "/api/v1/chat/completions"
	if err := postJSON(url, key, req, &resp, promptTimeout, true); err != nil {
		return promptPlan{}, err
	}

	if len(resp.Choices) == 0 {
		return promptPlan{}, errors.New("prompt model returned no choices")
	}

	return parsePromptPlan(resp.Choices[0].Message.Content)
}

func defaultBaseName(request string) string {
	re := regexp.MustCompile(`[^a-zA-Z0-9]+`)

	slug := strings.ToLower(strings.Trim(re.ReplaceAllString(request, "-"), "-"))
	if slug == "" {
		slug = "shot"
	}

	if len(slug) > maxSlugLen {
		slug = strings.Trim(slug[:maxSlugLen], "-")
	}

	return fmt.Sprintf("photobooth-%s-%s", time.Now().Format("20060102-150405"), slug)
}

func extForBytes(b []byte) string {
	switch {
	case len(b) > 3 && b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G':
		return extPNG
	case len(b) > 2 && b[0] == 0xFF && b[1] == 0xD8:
		return extJPG
	case len(b) > 11 && string(b[8:12]) == "WEBP":
		return ".webp"
	default:
		return extPNG
	}
}

func writeSidecar(opts options, base string, res *result) error {
	meta := map[string]any{
		"request":      res.Request,
		"prompt":       res.Prompt,
		"expression":   res.Expression,
		"aspect_ratio": res.AspectRatio,
		"refs":         res.Refs,
		"image_model":  res.ImageModel,
		"prompt_model": res.PromptModel,
		"effort":       res.Effort,
		"provider":     res.Provider,
		"modifiers":    res.Modifiers,
		"image_path":   res.ImagePath,
	}

	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("encode sidecar: %w", err)
	}

	path := filepath.Join(opts.outDir, base+".json")
	if err := os.WriteFile(path, b, fileMode); err != nil {
		return fmt.Errorf("write sidecar %s: %w", path, err)
	}

	return nil
}

func resolveModifiers(opts options) ([]modifier, error) {
	minCount, maxCount := opts.modifierMin, opts.modifierMax
	if opts.noModifiers {
		return nil, nil
	}

	if opts.modifierMin == 0 && opts.modifierMax == 0 {
		minCount, maxCount = defaultModMin, defaultModMax
	}

	if opts.modifierMin == 0 {
		minCount = opts.modifierMax
	}

	if opts.modifierMax == 0 {
		maxCount = opts.modifierMin
	}

	if minCount < 0 || maxCount < 0 || minCount > maxCount {
		return nil, fmt.Errorf("invalid modifier range %d-%d", minCount, maxCount)
	}

	catalog, err := loadModifierCatalog("")
	if err != nil {
		return nil, err
	}

	return pickRandomModifiers(catalog, minCount, maxCount)
}

func effortOrDefault(effort string) string {
	effort = strings.TrimSpace(effort)
	if effort == "" {
		return defaultEffort
	}

	return effort
}

func validEffort(effort string) bool {
	switch effort {
	case "low", "high", "max":
		return true
	default:
		return false
	}
}

func resolveProviderKeys(providerOpt string) (string, string, string, error) {
	provider := providerOrDefault(providerOpt)
	if !validProvider(provider) {
		return "", "", "", fmt.Errorf("unknown provider %q (allowed: nanogpt, openrouter)", provider)
	}

	key, err := loadAPIKey(provider)
	if err != nil {
		return "", "", "", err
	}

	chatKey := key
	if provider != providerNanoGPT {
		chatKey, err = loadAPIKey(providerNanoGPT)
		if err != nil {
			return "", "", "", err
		}
	}

	return provider, key, chatKey, nil
}
