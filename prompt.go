package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

const (
	promptErrBodyLimit = 500
	defaultRatio       = "2:3"
	ratioSquare        = "1:1"
	ratioWide          = "16:9"
	ratioTall          = "9:16"
	ratioLand          = "3:2"
	ratioPortrait      = "2:3"
	ratioStd           = "4:3"
	ratioVert          = "3:4"
)

// predefinedExpressions is the fallback pool used when the caller asks for a
// random expression or when the prompt model fails to pick a usable one.
// Sources: emotion sheets and prompt notes that actually worked in the logs
// (neroka-v4-0 2x2 face ref, v6-0 macro grid, v7-0 avatar variations, v9-0
// smile/pout, v11-0 7-slot prompt rules, v12-0 lockscreen pout/smile,
// v13-0 wallpaper tongue-out and calm stare).
var predefinedExpressions = []string{
	// 凛 + calm baseline (v4-0, v9-0, v13-0)
	"cold, dignified and arrogant, piercing gaze, no smile, quiet intensity",
	"calm neutral stare, closed lips, steady direct eye contact",
	"calm and spent, lips closed, dazed afterglow",
	// 笑い + soft/warm smiles (v4-0, v6-0, v9-0, v13-0 avatar)
	"warm playful genuinely happy soft-eyed smile",
	"genuine laugh, head slightly tilted, eyes crinkled, open smile",
	"gentle warm smile, soft happy expression",
	"tired but happy night-shift half-smile",
	"faint knowing smile, like she knows exactly what she is doing",
	// 甘え + pouts + aegyo (v4-0, v9-0, v12-0, v13-0)
	"soft pouty expression, lower lip slightly out, eyes a little wider, gentle gaze",
	"annoyed, longing and slightly stubborn pout, soft pouty lip",
	"slight playful pout with mouth closed, barely out tongue-tip aegyo",
	// Smirk / 小悪魔 (v6-0, v7-0, v11-0, v12-0)
	"mischievous bratty and teasing smirk, one eyebrow slightly raised",
	"smug closed-lip smile, one eyebrow raised, direct confident gaze",
	"playful smirk with tongue, little-devil energy",
	"heavy-lidded half-smirk, I know exactly what this is doing to you",
	// 妖艶 sultry (v4-0, v6-0)
	"heavy-lidded eyes, lips slightly parted, subtle half-smile, sultry",
	"sleepy teasing half-smile, warm heavy-lidded eyes",
	// playful / varied (v7-0, v11-0, v13-0)
	"winking playful, one eye closed, playful grin",
	"curious head tilt, eyebrows slightly raised, soft curious look",
	"surprised, eyes wide, mouth slightly open, cute startled expression",
	"wide eyes, open mouth, delighted shock",
	"humming, eyes closed, happy relaxed face",
	"unimpressed and arrogant, bored stare, one eyebrow arched",
}

// promptPlan is the JSON object the prompt model must return.
type promptPlan struct {
	Prompt     string   `json:"prompt"`
	Aspect     string   `json:"aspect_ratio"`
	Expression string   `json:"expression"`
	Refs       []string `json:"refs,omitempty"`
}

func ratioOrDefault(ratio string) string {
	ratio = strings.TrimSpace(ratio)
	if ratio == "" {
		return defaultRatio
	}

	return ratio
}

func validRatio(ratio string) bool {
	switch ratio {
	case ratioSquare, ratioWide, ratioTall, ratioLand, ratioPortrait, ratioStd, ratioVert:
		return true
	default:
		return false
	}
}

func parsePromptPlan(raw string) (promptPlan, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "```json")

	cleaned = strings.TrimPrefix(cleaned, "```")
	if idx := strings.LastIndex(cleaned, "```"); idx >= 0 {
		cleaned = cleaned[:idx]
	}

	cleaned = strings.TrimSpace(cleaned)
	if !strings.HasPrefix(cleaned, "{") {
		start := strings.Index(cleaned, "{")

		end := strings.LastIndex(cleaned, "}")
		if start >= 0 && end > start {
			cleaned = cleaned[start : end+1]
		}
	}

	var plan promptPlan
	if err := json.Unmarshal([]byte(cleaned), &plan); err != nil {
		return plan, fmt.Errorf("prompt model returned invalid JSON: %w (raw: %s)",
			err, truncate(raw, promptErrBodyLimit))
	}

	plan.Prompt = strings.TrimSpace(plan.Prompt)
	if plan.Prompt == "" {
		return plan, errors.New("prompt model returned empty prompt")
	}

	if !validRatio(plan.Aspect) {
		plan.Aspect = defaultRatio
	}

	plan.Expression = strings.TrimSpace(plan.Expression)

	return plan, nil
}

func pickRandomExpression() string {
	maxIdx := big.NewInt(int64(len(predefinedExpressions)))

	n, err := rand.Int(rand.Reader, maxIdx)
	if err != nil {
		return predefinedExpressions[0]
	}

	return predefinedExpressions[n.Int64()]
}
