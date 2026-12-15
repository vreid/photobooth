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
var predefinedExpressions = []string{
	"gentle soft smile",
	"calm neutral expression",
	"playful smirk",
	"shy pout",
	"surprised, eyes wide",
	"laughing softly",
	"sleepy, half-lidded eyes",
	"confident, slightly teasing look",
	"dreamy, faraway gaze",
	"warm closed-mouth smile",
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
