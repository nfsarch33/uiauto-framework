# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- browser-use lane: `BU_LLM_AGENT_HEADER` / `BU_LLM_AGENT_ID` send a caller-identity header with every LLM request (default `X-Helixon-Agent: browser-use`), so per-agent gateway policies see this lane as itself instead of sniffing the OpenAI client User-Agent.

### Added

- Laya decision-layer hardening: rune-safe state cap, answer schema
  validation at the client boundary (choice ∈ criteria, type match,
  populated values), `--min-confidence` recorded floor with
  `confidence_below_floor` evidence, refusal to decide on an empty page
  state, `no_error_continue` healthy-page option, `/healthz` version
  reporting, and pinned container deps (`laya==0.3.5`, `torch==2.14.0`
  CPU).
- browser-use executor lane: containerized service (CDP-attach only,
  never launches a browser), typed Go client, `ui-agent browser-use-run`
  command, and a deterministic WireMock LLM stub for CI e2e.
- Eval engineering: `pkg/eval` + `ui-agent eval` — suites, outcome
  metrics (task success, flake, latency percentiles, decision accuracy,
  Brier calibration), weighted rubrics with gates, JSON + markdown
  reports, `make eval-smoke` CI outcome gate, and `docs/eval.md`.

### Fixed

- A browser-use run closes the tabs it can be shown to have opened in the
  attached Chrome, on success, failure and timeout: the tabs the library
  said it created or the run drove, and the popups opened from those. A tab
  that was already open, or that another client of the same browser opened
  while the run was going, is left alone and named in the result. A timeout
  the browser library raises inside the budget is reported as the library's
  error and names the page targets that do not answer, instead of "run
  exceeded the budget". A request that cannot get the browser's turn inside
  ten seconds is answered "busy" (503) instead of waiting without a limit.
- The Go browser agent no longer opens a blank page on a Chrome with zero
  tabs before attaching: the current chromedp creates the session's tab
  itself and closes it on every exit, so the blank page was never used and
  was left behind. Two live rows on a throwaway headless Chrome hold the
  session to closing its own tab and leaving every other tab as it was.
- The nightly regression suite no longer opens a public site: its two
  example-domain tasks (confirm the heading, report the first link) read
  `examples/example-domain/index.html` on the local fixture server, and
  `TestNightlySuiteOpensOnlyFixturePages` keeps every scenario's page on
  that server.
- The nightly verdict gauge no longer reports a green run for a suite
  whose runs died. `<prefix>_ok` reads 1 only when the suite ran AND at
  least 90% of its task runs succeeded AND no executor was left with zero
  successes. A suite that ran 27 of 30 tasks, or one whose browser lane
  died while another lane passed, now reads 0. The gauge's HELP text
  states the new meaning.
- The browser-use executor's `/healthz` probes the CDP endpoint
  (`/json/version`) and reports `ok: false` when the attached browser is
  gone, instead of answering `ok: true` for a process that is up but
  cannot drive a browser. The nightly health gate honours that flag, so a
  dead CDP is a `not_run` rather than a run full of failures.

- `NewMetrics` panicked on duplicate registration (`go test -count>1`,
  in-process serve restarts); it is now idempotent per registerer.
- Circuit-breaker Prometheus collectors were only registered on the
  first caller's registry; they now register on every passed registerer.

### Added

- Extracted a generic Go UI automation framework with `ui-agent` CLI,
  CDP/chromedp browser automation, self-healing selector tiers, OmniParser
  visual grounding, and natural-language scenario execution.
- Added plugin seams for custom actions, scenario loaders, authentication, and
  visual verification.
- Added Docker Compose integration testing with headless Chrome, Postgres, and
  an OmniParser-compatible stub.
- Added public example scenarios and documentation for architecture, scenario
  format, plugin extension, and coverage reproduction.
- Added open-source community, security, CI, and release assets.

### Changed

- Raised short-mode unit coverage above the 80 percent readiness target.

### Fixed

- Fixed `pkg/domheal` circuit breaker cooldown measurement to use monotonic
  elapsed time instead of truncated Unix seconds, which let the breaker
  half-open early at wall-second boundaries and stall past its cooldown when
  NTP stepped the wall clock. Its unit test now injects a deterministic clock
  instead of sleeping, removing an intermittent full-suite failure.

### Security

- Added a forbidden target-specific string lint guard so the framework remains
  generic and downstream scenario data stays outside the public module.
