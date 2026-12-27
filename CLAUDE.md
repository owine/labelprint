# CLAUDE.md

Guidance for Claude Code in this repository. User-facing behaviour and configuration live in `README.md`; this file
covers how the code is built and the constraints that aren't visible from it.

**Versions are not restated here.** Go, the base images and every apk pin live in `go.mod` and the `Dockerfile`. The
current release is the latest published GitHub Release (`gh release view`).

## What it is

A single Go binary that serves an embedded page (`web/`) and talks IPP to LPrint, which runs
on the Docker host (not in a container) and drives the label printer; developed against a Zebra GX420t. It
runs behind a reverse proxy with an auth layer, since it has no login of its own. `deploy/compose.yaml` is an
example stack. The repo is public: keep real hostnames, addresses and deployment details out of it.

| file | role |
|---|---|
| `ipp.go` | hand-written IPP/2.0 encoder/decoder and the four operations used: Print-Job, Cancel-Job, Get-Printer-Attributes, Get-Jobs |
| `detect.go` | content sniffing (PDF/PNG/JPEG/GIF magic, ZPL by `.zpl` or `^XA…^XZ`), page-range parsing |
| `render.go` | `pdfinfo`/`pdftoppm` wrapper: page geometry, page and box renders, path B (render to the label's dots), scratch files on the `/tmp` tmpfs |
| `geom.go` | `box` (fractions of the page as displayed), page geometry, the pdftohtml offset table, `crops`/`layout` parsing |
| `crop.go` | label detection on a 50 dpi ink mask: XY-cut, label-sized test, frame stripping, UPS doc-tab split |
| `native.go` | path A: embedded bitmaps printed 1:1 (pdfimages gate, pdftohtml positions, verified against a render) |
| `imagepdf.go` | images: header checks before decoding (side, JPEG scan count, decode-memory estimate), the ppi rule, decode to gray on white, and a minimal one-page PDF writer, so PNG/JPEG/GIF run through the PDF pipeline as page 1 |
| `labels.go` | per page: which boxes (and the skip rule), and each box's label (path A, else B) |
| `bitmap.go` | gray-image helpers: threshold, rotate, trim, centre |
| `zpl.go` | ZPL preview via zebrash (`github.com/Gobbo89/zebrash`; zebrash and gozxing are the module dependencies): panic recovery, timeout, canvas from `^PW`/`^LL` or the media |
| `zpltrack.go` | ZPL tracking numbers from `^BC`/`^B3` field data (Code 128 invocation codes applied); `^FH`, `^FN` and `^DF` skipped |
| `zpltop.go` | `ZPL_LABEL_TOP`: parses it, and inserts `^LT` (and `^PO`) after each `^XA` of raw ZPL on its way to the printer |
| `classify.go` | tracking numbers by format, in rank order: UPS `1Z`, USPS IMpb (GS1 split or by length), FedEx Ground/Express, USPS plain. Never plain 12/15 digits. The FedEx lengths and slices are from third-party sources, not a FedEx-published spec |
| `barcode.go` | the barcode check's decode with gozxing (`github.com/makiuchi-d/gozxing`): whole image, row bands, column bands, QR, early stop on rank 1–2; per label a size guard, downscale and `recover` |
| `check.go` | the check store behind `GET /api/check/{token}`: tokens, TTL, cap, budget, one decode slot with a 2 s timeout, cancelling a token nobody polls |
| `media.go` | turns LPrint's `media-supported` PWG names into dropdown labels and sizes |
| `server.go` | HTTP handlers, upload limits, the print flow, cross-origin protection, security headers |
| `maintenance.go` | `POST /api/printer/maintenance`: "feed a label" (a one-dot box) and "test label" as ZPL jobs. No remote calibrate: that's SmartCal at the printer |
| `testlabel.go` | the darkness/speed test label: server-side ZPL packed into the selected media, leaving out what doesn't fit; never sets `~SD`/`^MD`/`^PR` |
| `share.go` | phone sharing: `POST /share` holds a checked upload in memory under a one-time token for the page's preview |
| `web/` | the page: vanilla JS, owine design tokens (`tokens.css`), vendored fonts. No build step |
| `shortcut/` | source (XML plist) of the signed iOS Shortcut served as `web/labelprint.shortcut`; see below |

## Constraints that shaped the code

Verified against the live LPrint (Get-Printer-Attributes) and the LPrint/PAPPL sources:

- LPrint accepts `application/vnd.zebra-zpl`, `image/png`, `image/jpeg`, `image/pwg-raster`, `image/urf`. **No PDF**,
  so PDFs are rasterised here.
- `multiple-document-jobs-supported = false`, so it's one Print-Job per label.
- `page-ranges` isn't a job-creation attribute, so ranges are applied at render time.
- LPrint's ZPL driver (`lprint_zpl_printfile`) copies raw data through once and **ignores `copies`**. ZPL copies are
  made by repeating the document in a single job. Don't "fix" this by sending `copies`.
- `^LT` and `^PO` stay set on the printer after a job (for `^PO`, Zebra's guide: "retained until another ^PO command is
  received, or the printer is turned off"). LPrint's raster jobs send their own (`^POI`, and `^LT` from the queue's
  top offset); raw ZPL inherits them. `ZPL_LABEL_TOP` (opt-in) therefore gives every format an explicit `^LT` and
  `^PO`, whichever way up it is. It applies only where a job is sent: `buildJobs`, before `repeatZPL`, and
  `handleMaintenance`. The preview, fit warning and tracking use the upload. Off, the bytes sent are the upload's. It
  never fails a print: a format with its own `^LT` or `^DF` is left alone (its `^PO` still carries on to the next), and
  so is a whole file with `~DY`, `^JU` (`^JUS` would save an earlier format's `^LT` to the printer) or a `^CC`/`~CC`
  to anything but `^`.
- PAPPL's image path does honour `copies`, `print-scaling` and auto-rotation, so the PNG labels made from PDFs and images rely on
  them.
- PDF labels are thresholded to pure black/white at the printer's dots, so PAPPL's dither never sees gray.
- Labels never enlarge: path B scales by `min(1, fit)` and path A is 1:1. Carriers ask for true size. The page warns
  when a label shrinks below 95% / 87%.
- Detection counts anything under gray 240 as ink, so hairline label borders survive the 50 dpi render. A thin frame
  round a label image is stripped, but only at a dead end (no gutters, not label-sized); a doc tab is at most 0.2x
  the media's long side.
- In `layout=auto`, a page with no label is skipped when other selected pages have labels. Pages the user gave
  `crops` for count as having labels and are never skipped.
- Native passthrough (path A) only applies after the bitmap matches a render of the box, and it never scales.
  Verification is local (a sliding window, plus a check for stray ink beside the image), runs at the image's own
  resolution, and refuses when anything else is drawn in the box (e.g. a generator's logo over the bitmap). That's on
  purpose: falling back to a render is safe, printing hidden content is not.
- Images are wrapped as one-page PDFs, and decoded inside the pipeline slot and the request deadline. Go's image
  decoders trust the header and never check a context, so `checkImage` refuses before decoding: over 4000 px a
  side, over 64 JPEG scans (counted as `FF (FF)* DA` byte sequences, not parsed), or a header-based memory
  estimate over 96 MB. The Dockerfile sets `GOMEMLIMIT`. Keep all of them.
- pdftohtml clamps `-zoom` to 3 and reports positions relative to the MediaBox (see `htmlOffset`).
- Logs carry no poppler output or label text, only page numbers and fixed reasons.
- zebrash is the [Gobbo89 fork](https://github.com/Gobbo89/zebrash): upstream
  [ingridhq/zebrash](https://github.com/ingridhq/zebrash) has been unmaintained since its maintainer left Ingrid in
  2026, and the fork carries the fixes (Code 128 `>5`, size limits for malformed ZPL). It's one person's fork, so
  Renovate never automerges it; read each update's diff before merging.
- zebrash has no panic recovery of its own and is fed untrusted uploads, so `zpl.go` recovers and times out around
  it. The fork's malformed-ZPL limits don't change that: keep both. A failed ZPL preview is reported in the page
  (`previewError`) and must never block printing.
- gozxing is fed untrusted label images, so the barcode check gives it a `recover`, a 2 s timeout, a size guard
  (under 8 px refused, over 16 Mpx halved) and fuzzing (`FuzzBarcodeDecode`). Each decode builds its own
  `BinaryBitmap`: a shared one is the race fixed upstream in PR #75. gozxing takes no context, so a decode that
  times out keeps the one check slot until it returns, which stops all checks meanwhile (logged once). The check
  is a hint and never blocks printing. The `bench` CI job warns over 250 ms a label on arm64; then cut the bands
  (e.g. to 6 per orientation).
- The printer can report `media-empty` while printing fine, so state reasons are shown as warnings and never block a
  print.
- Cancel-Job is in `operations-supported` and takes `printer-uri` + `job-id`. PAPPL refuses a completed, canceled or
  aborted job with `client-error-not-possible`, and an unknown id with `client-error-not-found`; those messages are
  shown as LPrint sent them. A processing job only stops at its next page, so it can read "processing" for a moment
  after a successful cancel. Without an LPrint `auth-service`, PAPPL doesn't check that the canceller owns the job.
- A share (`/share`, the manifest's `share_target`) only stages a file for the preview and never prints. Shares stay
  in memory, single use, for at most 10 minutes. `web/sw.js` has no fetch handler on purpose. Without any service
  worker, Android Chrome loads the start page and waits up to 5 s before sending a share. A fetch handler would see
  every request, and must never cache anything. The app icons are `web/favicon.svg` rasterised with
  `rsvg-convert` (192 and 512 px). The maskable icon is the same mark without the rounded corners.

Never send to port 9100 directly. Every job must go through LPrint so it appears in LPrint's job list.

## Privacy

Labels contain names and addresses. Don't add any outside service (Labelary etc.) for rendering or previews;
ZPL previews use zebrash in-process for exactly this reason. Don't log
filenames or document contents (logs carry
kind, size, copies, media, an image's ppi and ppi source, barcode-check status counts, and job ids only; never a
tracking number, gozxing's error text or a panic value), and never commit real label
files (`.gitignore` blocks `*.zpl`, `*.pdf`, `*.png`, `*.jpg`,
`*.jpeg` and `*.gif` outside `testdata/`, the app icons excepted). The page loads nothing third-party; the CSP is
`default-src 'self'`.

## The iOS Shortcut

`web/labelprint.shortcut` is a signed build of `shortcut/labelprint.shortcut.xml` (the XML lives outside `web/` so it
isn't served). Actions 0 and 1 are Texts holding `https://labelprint.example` and `paste-your-share-key`, which two
import questions (`ActionIndex` 0 and 1, `ParameterKey` `WFTextActionText`) replace with the user's address and share
key. Import questions can only fill plain action parameters, hence the Texts. The rest POSTs Shortcut Input to
`<address>/share` as form field `file`, with headers `Accept: application/json` and `X-Labelprint-Share: <key>`, and
opens `<address>` + the reply's `url`. If you insert or reorder actions, fix the questions' `ActionIndex`. labelprint
never checks the share key: the auth proxy matches it (README, "Letting the shortcut past your auth proxy"), so don't
add an app-side check. A key left as the placeholder is sent harmlessly. Edit the XML, never the signed file, and keep
real addresses and keys out of it. Rebuild:

```sh
plutil -lint shortcut/labelprint.shortcut.xml
plutil -convert binary1 -o /tmp/unsigned.shortcut shortcut/labelprint.shortcut.xml
shortcuts sign --mode anyone --input /tmp/unsigned.shortcut --output web/labelprint.shortcut
```

Signing needs a Mac signed in to iCloud. The signed file is an AEA archive whose only identity is a fresh
Apple-issued certificate with a random CN, but check it (`strings web/labelprint.shortcut`) for a name, email or
address before committing a new build. The certificate expires about a year after signing, so re-sign if iOS starts
refusing the import.

## Commands

```sh
go test -race ./...                                  # PDF tests skip without poppler
go test -count=1 -coverprofile=coverage.out ./... && go tool cover -func=coverage.out  # CI's coverage run
go test -run '^TestDecodeLiveHeap$' .               # the one test -race leaves out
UPDATE_FIXTURES=1 go test -run Fixture               # after changing makeLabelPDF
go test -run '^$' -fuzz '^FuzzZPLPreview$' -fuzztime 5m .  # crashers land in testdata/fuzz/
go test -run '^$' -fuzz '^FuzzBarcodeDecode$' -fuzztime 5m .
go test -run '^$' -fuzz '^FuzzZPLLabelTop$' -fuzztime 5m .
go test -run '^$' -bench '^BenchmarkDecodeLabel$' .         # one worst-case label's barcode check
docker buildx build --platform linux/arm64 -t labelprint:test --load .
docker run --rm -p 8080:8080 --read-only --cap-drop ALL --tmpfs /tmp labelprint:test
```

Lint like CI: `gofmt -l .`, `go vet ./...`, hadolint on `Dockerfile`, `yamllint .github/ deploy/`, `npx @kjanat/actionlint@1.17.1`
(CI's fork; Homebrew's `actionlint` is rhysd 1.7.12, which predates ubuntu-26.04 and rejects its runner labels). It runs
the `shellcheck` on your PATH, which can be newer than the one in CI's image and report more.

Every test starts with `t.Parallel()` except these, which stay serial:

- Tests that reach `t.Setenv`, including through `shimTool` or `breakDetection`. Go panics if they're parallel.
- Tests that read process-wide numbers (`runtime.MemStats`, `testing.AllocsPerRun`).
- Tests that bound wall-clock time, and all of `check_test.go`, which runs on real timers of a few hundred ms.

Outside the `t.Setenv` case, which Go enforces, a serial test's comment says why. `TestDecodeLiveHeap` is also built
only without `-race` (`!race`): the race detector makes it about 20x slower and finds nothing in one goroutine. The
test server raises the check store's timeout from 2 s to `testCheckTimeout` (20 s a label) and its unpolled cancel to
1 min, so that a correct read under load can't fail as a timeout. `checkResults` polls for one label's timeout more
than the labels' total, so a slow check ends as timeouts rather than outlasting the poll.

## CI/CD

- `ci.yml`: lint, `go test`, `coverage` (the tests again without `-race`, which makes coverage slow; fails when the
  total is under `COVERAGE_MIN`, set in its "Coverage floor" step), `fuzz` (30 s each of `FuzzZPLPreview`,
  `FuzzBarcodeDecode` and `FuzzZPLLabelTop`, one matrix leg each, alongside the tests; the barcode leg
  also runs `TestDecodeLiveHeap` without `-race`), and `bench`, which times the barcode check of a worst-case label on `ubuntu-26.04-arm` for the PR. Then
  `docker-build` builds each arch on a native runner (`ubuntu-26.04` and
  `ubuntu-26.04-arm`) and smoke-tests it hardened: refuses to start without `LPRINT_URI`, read-only, no caps,
  non-root, PDF, image and ZPL render, font substitution, cross-site POST refused. A Trivy scan (fixable HIGH/CRITICAL)
  then reports in the job summary. It's advisory and never fails the job: image CVE scans don't gate merges, or a base
  image that lags its fix would block every PR. On `main`, `push-image` pushes each arch by digest, `publish-image`
  joins them and tags `:sha-<long>` (and `:main` if still head), and `code-scanning` uploads Trivy's full SARIF report
  to the Security tab, which is the full picture; `apk-pin-issue` tracks the pins. Jobs that run PR
  code hold no write token. Keep the matrix `runner:` lines in their one-line shape; Renovate's `github-runners`
  manager tracks them.
- `release-drafter.yml` + `.github/release-drafter.yml`: the shared fleet config from `owine/renovate-config`. The
  embedded `release-summary.js` is an identical fleet copy; don't edit it here.
- `release.yml` (fleet copy from doc-scanner): publishing the draft retags the `:sha-<long>` digest as
  `X.Y.Z`/`X.Y`/`X`/`latest`, without a rebuild. Image tags have no `v`.

PR titles are conventional commits (`feat:`, `fix:`, `deps:` … see `owine/renovate-config`'s README). They drive the
release notes and version bump. PRs are squash-merged.

## Dependency management

Renovate extends the `owine/renovate-config` presets (base, automerge, go, docker, alpine). The apk pins track the
Alpine line set by `branch=v3.XX` in `.github/renovate.json`. When the Alpine base crosses a release line, bump the base
tag and digest, every apk pin and that `branch=` in one PR.

A package that's already in the base image, directly or through its apk origin (e.g. openssl → libcrypto3/libssl3),
is pinned only to pull a repository fix in before a new base image of that release line ships it. CI's "Flag apk pins the base image already satisfies" step warns once the
base has caught up; then drop the pin (and its Dockerfile comment) in the PR that bumps the base. On `main`, the
`apk-pin-issue` job keeps an issue labelled `apk-pin-satisfied` open while any pin is satisfied, and closes it once none
are.

The shared `go` preset owns the Go rules; the only Go rules in this repo are the zebrash and gozxing ones (below). The preset gives: `go mod tidy` on every gomod
update, indirect modules tracked (that's where zebrash's CVEs land), `golang.org/x/*` as one group, and one
`go toolchain` PR for the golang image and go.mod's `go` directive, so CI and the image use the same Go. The `go`
directive now actually bumps; under the fleet's `rangeStrategy: pin` it never did. Go patches automerge; a Go minor
(1.27 -> 1.28) opens as a manual-review PR with a 7-day soak. While that minor PR is open no Go patch PR opens, because
the shared preset always targets the newest release. The image then misses the security releases Go ships for the
previous minor, so merge the minor soon after reviewing it. `deploy/compose.yaml` is an example and is ignored, so it
keeps the floating `latest` tag.

The zebrash rule: `github.com/Gobbo89/zebrash`, plus `github.com/ingridhq/gg` and `github.com/ingridhq/maxicode` (still
pulled from the abandoned upstream org), get their own group, no automerge and a `needs-review` label.
Vulnerability-fix PRs are the exception: the shared `vulnerabilityAlerts` config automerges them and is applied with
`force`, which a packageRule can't override.

The gozxing rule: `github.com/makiuchi-d/gozxing` gets its own group, no automerge and a `needs-review` label, with
the same vulnerability-fix exception. It's treated like zebrash because it is barely maintained: one tag (v0.1.1,
2021), and master last changed in 2025-07. It's pinned to a master pseudo-version, because the tag lacks the
`*image.Gray` fast path and the PR #75 race fix. Renovate would rarely see a release, so its updates
arrive as digest PRs. gozxing decodes untrusted images in-process: read each update's diff, and check that the
bounds tests and `FuzzBarcodeDecode` pass. `go mod tidy` alone resolves the old tag, so bump it with
`go get github.com/makiuchi-d/gozxing@<pseudo-version>`. It pulls in `golang.org/x/xerrors`, which the preset's
`golang.org/x/*` group covers.

Advisories don't follow the fork. The Go vulnerability database, GHSA and Trivy match by module path, so a CVE filed
against `github.com/ingridhq/zebrash` won't flag `github.com/Gobbo89/zebrash`, although most of its code is the same.
When reviewing a fork update, or every few months, check upstream's advisories
(github.com/ingridhq/zebrash/security and the Go vuln DB entry for that path) by hand.
