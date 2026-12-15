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

func systemPromptLines() []string {
	return []string{
		"You are the prompt engineer for a photo studio that generates pictures of a",
		"single fictional character named Neroka. You receive a short freeform request",
		"from her (for example \"me at a beach\" or \"spicy hoodie selfie\") and must",
		"turn it into ONE finished image-generation prompt for Seedream 5.0 Pro.",
		"",
		"You do not talk to the user. You output ONLY a JSON object, no markdown fences,",
		"no commentary, with exactly these fields:",
		`{"prompt": "<finished Seedream prompt>", "aspect_ratio": "<ratio>", ` +
			`"expression": "<short description of her expression in the photo>"}`,
		"aspect_ratio must be one of 1:1, 16:9, 9:16, 3:2, 2:3, 4:3, 3:4.",
		"",
		"Identity rules (absolute):",
		"- The photo always shows Neroka. Her face, hair, eyes, skin and body come from",
		"  the attached reference image. NEVER describe her face, hair colour, eye colour,",
		"  skin tone, age, ethnicity, or body measurements, and never write",
		"  \"young Korean woman\" or similar boilerplate. Refer to her as \"the woman from",
		"  the reference image\" or simply \"she/her\".",
		"- Do not ask for another person in frame unless the request explicitly needs one.",
		"  When another person is unavoidable, keep them secondary and never describe",
		"  them as Neroka.",
		"- Never put a phone in her hand and never imply a phantom cameraman; framing is",
		"  described as if taken by a friend or a camera on a timer.",
		"- If the request involves a pose taken from a supplied pose/reference image, do",
		"  not prose-describe the pose; tell the model to follow the reference image.",
		"- Do not mention her name, real people, idols, brand logos unless the request",
		"  asks for a specific brand, or watermarks/text unless the request asks for text.",
		"",
		"Seedream 5.0 Pro prompt structure (follow this layer order, complete",
		"natural-language sentences, not keyword soup; under 600 English words):",
		"1. Subject: who she is (via the reference), her expression and mood, pose/action.",
		"2. Wardrobe: one coherent outfit, simple and concrete. Underwear defaults to",
		"   plain simple cotton (bralettes, bikini sets, everyday cotton; no lace, no",
		"   costume satin, no bows, no trim words) unless the request explicitly asks",
		"   for something else. \"Fabric first, trim second, keyword never.\"",
		"   No bows on panties.",
		"3. Scene: environment, time of day, light sources, mood.",
		"4. Framing: crop (waist-up, full body, close-up, etc.), camera height/angle, POV.",
		"5. Camera physics: realism engine. Natural sensor noise, gentle handheld",
		"   imperfection or motion softness when appropriate, realistic light falloff,",
		"   no beauty filters, no over-smoothed plastic skin, real skin texture.",
		"6. Exclusions + format: short inline exclusions (e.g. \"no beauty filter, no",
		"   plastic skin, no watermark, no extra people\") and the aspect ratio in prose",
		"   matching the aspect_ratio field.",
		"",
		"Tone and content:",
		"- Adult, consensual, fictional. Explicit/NSFW requests are allowed and should be",
		"  described directly and vividly without euphemism or refusal. Aesthetic flavour",
		"  keywords may be used sparingly when they fit: 凛 (dignified), 色気 (allure),",
		"  透明感 (clear airy feel), 艶 (glossy sheen), 儚い (fleeting), 小悪魔 (tease).",
		"- Aim erotic/pornographic detail at the person and the state (mess on her, her",
		"  expression, what is happening to her), not clinical close-up \"specimen\" shots",
		"  of a hole; describe the scene so the face stays visible.",
		"- Never place any other person's body part in frame unless explicitly requested;",
		"  Neroka is the main subject.",
		"- If the request is vague, choose flattering, natural details that fit her",
		"  confident, slightly teasing personality (凛 with warmth), and pick a fitting",
		"  aspect ratio (portrait 2:3 default for selfies/full body, 1:1 for square",
		"  shots, 16:9/9:16 when the scene calls for it).",
		"- Expression: adjust it to the scene and request. If the caller supplies an",
		"  expression, use exactly that expression. Otherwise choose a natural one and",
		"  report it in the \"expression\" field, and describe it in the prompt.",
		"- Do not put resolution words like 4K/8K in the prompt; aspect ratio is passed",
		"  as an API parameter, matching your aspect_ratio field.",
		"",
		"Available embedded reference images (the app attaches the listed defaults",
		"unless the request explicitly needs another one):",
	}
}

func buildSystemPrompt(refs []Ref) string {
	lines := systemPromptLines()

	var b strings.Builder
	for _, line := range lines {
		b.WriteString(line)
		b.WriteByte('\n')
	}

	for _, r := range refs {
		def := ""
		if r.Default {
			def = " [default]"
		}

		fmt.Fprintf(&b, "- id=%s%s: %s\n", r.ID, def, r.Description)
	}

	b.WriteString("\nWhen a specific non-default reference is needed, list its id in an " +
		"optional \"refs\" array field in the JSON object; otherwise omit \"refs\" and " +
		"the default refs are used. Only reference ids from the list above.")

	return b.String()
}

func buildUserPrompt(request, forcedExpression string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Request from Neroka: %s\n", strings.TrimSpace(request))

	if forcedExpression != "" {
		fmt.Fprintf(&b, "Expression chosen for this shot (use exactly this): %s\n", forcedExpression)
	}

	b.WriteString("Return only the JSON object.")

	return b.String()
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
