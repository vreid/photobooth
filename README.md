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
| `--expression TEXT` | force an expression instead of letting the model choose |
| `--random-expression` | pick a random expression from the predefined set |
| `--n N` | images to request, 1-4 (default 1) |
| `--dry-run` | show the planned prompt without calling the image API |
| `--json` | print a JSON result instead of only the saved path |
| `--help`, `-h`, `--usage` | show help |

Each saved image gets a sidecar `.json` with the request, final prompt, expression, aspect ratio,
refs, and model names.

## Embedded references

`assets/refs/manifest.json` lists embedded reference images with `id`, `file`, `description`,
`default`, and `tags`. To add a new ref (for example a different face ref or a pose ref), drop the
image into `assets/refs/`, add an entry to the manifest, and rebuild. The prompt-writing model sees
the manifest entries and can pick a non-default ref when a request calls for one.

Current default: `clean_v1` (`assets/refs/neroka_face_ref_clean_v1.jpg`).

## How it works

1. Parse the request with `urfave/cli/v3`.
2. `POST /api/v1/chat/completions` with `yetalabs/kimi-k3.1-pro-abliterated` and the studio system
   prompt (identity carried by the reference, six-layer Seedream structure, inline exclusions,
   imperfection engineering, no face descriptors, no phone/phantom cameraman, no bows, etc.).
   The model returns strict JSON: `prompt`, `aspect_ratio`, `expression`, optional `refs`.
3. `POST /api/v1/images/generations` with `bytedance/seedream-v5.0-pro`, `showExplicitContent: true`,
   `imageDataUrls` containing the embedded refs, and the selected ratio as `resolution`.
4. Decode `b64_json`, save the image and sidecar, print the path.

The normalized `/api/v1/images` endpoint rejects Seedream Pro in some regions (tested from Germany:
`403 model_unavailable_in_country`), so the app uses the legacy `/api/v1/images/generations` route
which works with `imageDataUrls`.

## Notes

- Explicit requests are allowed; photobooth does not refuse content.
- Prompt rules baked into the system prompt include: never describe hair/eyes/skin/age/ethnicity,
  plain cotton underwear unless explicitly requested, no bows on panties, no clinical close-ups,
  no extra people, no text/watermarks unless asked, no 4K/8K words, and natural camera
  imperfection.
- `PHOTOBOOTH_FULL_HELP=1` is the full usage switch.
