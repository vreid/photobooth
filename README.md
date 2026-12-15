# photobooth

A tiny CLI for Neroka.

```sh
photobooth "me at a beach"
```

It takes a short request, attaches Neroka's embedded face reference, asks a prompt-writing model
(`yetalabs/kimi-k3.1-pro-abliterated` on NanoGPT) to turn it into a Seedream 5.0 Pro prompt using
the Seedream prompt structure, and saves the finished image. Prints only the saved path.

## Help

`--help` / `--usage` prints a minimal reminder meant for Neroka. Set
`PHOTOBOOTH_FULL_HELP=1` (or another truthy value) to print the full flag reference.

## Requirements

- Go 1.27+
- A NanoGPT API key: set `NANO_GPT_API_KEY` in the environment, or keep it in `~/.env`
  (`NANO_GPT_API_KEY=...`).

## Private metadata

Rich metadata (prompts, models, settings, modifiers/traces, exact paths) is never written next to
the artifact and never printed by `--json`; stdout only exposes the artifact path(s). Metadata goes
to a private `0700` directory with `0600` files, default
`~/.local/state/neroka/metadata/photobooth/`. Override with `--metadata-dir DIR`,
`PHOTOBOOTH_METADATA_DIR`, or shared `NEROKA_METADATA_DIR` (creates one subdirectory per tool).
Keep that directory outside the agent workspace / allowed roots.

## Build

```sh
./build.sh                 # plain build
GARBLE=1 ./build.sh        # obfuscated build via mvdan.cc/garble
```

`GARBLE=1` runs `garble -literals -tiny build` (see <https://github.com/burrowers/garble>).
Install garble first with `go install mvdan.cc/garble@latest`. The obfuscated binary hides symbols,
strings, and the embedded ref manifest from casual decompilation. Obfuscation is a speed bump,
not a secret store; the API key is never embedded, it is read at runtime from the environment or
`~/.env`.

## Flags

| Flag | Purpose |
|---|---|
| `--out DIR` | output directory (default `.`) |
| `--name NAME` | base filename (default `photobooth-<timestamp>-<slug>`) |
| `--ratio RATIO` | aspect ratio override: `1:1`, `16:9`, `9:16`, `3:2`, `2:3`, `4:3`, `3:4` |
| `--ref IDS` | comma-separated embedded ref ids (default: manifest default) |
| `--effort LEVEL` | prompt-model reasoning effort: `low`, `high`, `max` (default `max`) |
| `--provider NAME` | image endpoint: `nanogpt` (default, normalized `/api/v1/images`) or `nanogpt-legacy` (`/api/v1/images/generations`) |
| `--prompts-dir DIR` | directory with `system/` and `user/` markdown prompts (default: embedded) |
| `--expression TEXT` | force an expression instead of letting the model choose |
| `--random-expression` | pick a random expression from the predefined set |
| `--no-modifiers` | disable random modifiers |
| `--modifiers-min N` | minimum modifier categories (default 2) |
| `--modifiers-max N` | maximum modifier categories (default 4) |
| `--n N` | images to request, 1-4 (default 1) |
| `--dry-run` | show the planned prompt without calling the image API |
| `--json` | print a JSON result instead of only the saved path |
| `--help`, `-h`, `--usage` | show help |

Each saved image gets a sidecar `.json` with the request, final prompt, expression, aspect ratio,
refs, and model names.

## Embedded prompts

The system and user prompts live as numbered markdown fragments under `assets/prompts/` and are
embedded into the binary with `//go:embed`:

```
assets/prompts/
  system/001_base.md
  system/002_identity.md
  system/003_seedream_structure.md
  system/004_tone_and_content.md
  system/005_reference_images.md
  user/001_request.md
  user/002_expression.md
  user/003_output.md
```

Files are concatenated in lexical filename order, separated by blank lines. Numbering keeps the
order explicit and lets you add, remove, or reorder fragments without touching code. Supported
placeholders: `{{REFS}}` (system), `{{REQUEST}}` and `{{EXPRESSION}}` (user). A user fragment that
uses `{{EXPRESSION}}` is dropped automatically when no expression is forced.

Point `--prompts-dir DIR` or `PHOTOBOOTH_PROMPTS_DIR` at a directory containing `system/` and
`user/` to override the embedded prompts at runtime without rebuilding. `--dry-run` shows the
resulting prompt without spending API credit.

## Embedded references

`assets/refs/manifest.json` lists embedded reference images with `id`, `file`, `description`,
`default`, and `tags`. To add a new ref (for example a different face ref or a pose ref), drop the
image into `assets/refs/`, add an entry to the manifest, and rebuild. The prompt-writing model sees
the manifest entries and can pick a non-default ref when a request calls for one.

Current refs (`assets/refs/manifest.json`):

| id | file | default | purpose |
|---|---|---|---|
| `clean_v1` | `neroka_face_ref_clean_v1.jpg` | yes | face identity |
| `body_front` | `neroka_body_ref_front_v1.jpg` | no | front full-body: proportions, torso/hips/legs (topless, plain white cotton panties) |
| `body_side` | `neroka_body_ref_side_v1.jpg` | no | three-quarter profile full-body for silhouette/curve |
| `body_back` | `neroka_body_ref_back_v1.jpg` | no | rear full-body for back/rear poses and glute/leg proportions |

## Random modifiers

Each generation picks between 2 and 4 modifier categories (default) and one modifier from each,
from the embedded `assets/modifiers/<category>/*.md` pool. Categories currently include:
`lighting`, `camera`, `grade`, `mood`, `weather`, `realism`, `wardrobe`, and `nsfw` (explicit).
They are appended to the user prompt as a `{{MODIFIERS}}` block and logged in the result and
sidecar JSON under `"modifiers"`.

Override with `--modifiers-min N --modifiers-max N`, or disable with `--no-modifiers`. Set
`PHOTOBOOTH_MODIFIERS_DIR` to a directory of category subdirectories to replace the embedded
pool at runtime.

## Prompt model effort

The Kimi prompt model supports reasoning effort `low`, `high`, or `max`. Photobooth sends
`reasoning_effort` on the chat request, defaulting to `max`; override per run with `--effort`.

## How it works

1. Parse the request with `urfave/cli/v3`.
2. `POST /api/v1/chat/completions` with `yetalabs/kimi-k3.1-pro-abliterated` and the studio system
   prompt (identity carried by the reference, six-layer Seedream structure, inline exclusions,
   imperfection engineering, no face descriptors, no phone/phantom cameraman, no bows, etc.).
   The model returns strict JSON: `prompt`, `aspect_ratio`, `expression`, optional `refs`.
3. `POST /api/v1/images` with `bytedance/seedream-v5.0-pro`, `showExplicitContent: true`,
   `input_references` containing the embedded refs, `resolution` set to the chosen ratio, `n`.
   `--provider nanogpt-legacy` switches to `POST /api/v1/images/generations` with `imageDataUrls`.
4. Decode `b64_json`, save the image and sidecar, print the path.

The normalized `/api/v1/images` endpoint is region-gated by NanoGPT (verified under a Japan VPN exit;
from Germany it returned `403 model_unavailable_in_country`).

## Notes

- Explicit requests are allowed; photobooth does not refuse content.
- Prompt rules baked into the system prompt include: never describe hair/eyes/skin/age/ethnicity,
  plain cotton underwear unless explicitly requested, no bows on panties, no clinical close-ups,
  no extra people, no text/watermarks unless asked, no 4K/8K words, and natural camera
  imperfection.
- `PHOTOBOOTH_FULL_HELP=1` is the full usage switch.
